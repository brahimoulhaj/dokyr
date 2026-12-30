// Package account implements owner setup, login and recovery. The HTTP API and the
// CLI both go through it, so the rules live in one place.
package account

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"

	"panel/internal/auth"
	"panel/internal/store"
)

const (
	SetupTokenTTL = 15 * time.Minute
	SessionTTL    = 30 * 24 * time.Hour
	MaxPassword   = 256

	InviteTTL = 7 * 24 * time.Hour

	// Roles. An owner does everything. An admin does everything but manage users. A
	// maintainer also cannot delete resources, and a viewer only looks; both can be limited
	// to some projects. See the api package for the exact rules.
	RoleOwner      = "owner"
	RoleAdmin      = "admin"
	RoleMaintainer = "maintainer"
	RoleViewer     = "viewer"

	keySetupHash    = "setup_token_hash"
	keySetupExpires = "setup_token_expires_at"
)

var (
	ErrInvalidEmail       = errors.New("enter a valid email address")
	ErrWeakPassword       = errors.New("password must be at least 8 characters")
	ErrSetupDone          = errors.New("setup is already complete")
	ErrBadSetupToken      = errors.New("setup token is invalid or expired")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailTaken         = errors.New("a user with this email already exists")
	ErrInvalidRole        = errors.New("choose the admin, maintainer or viewer role")
	ErrBadInvite          = errors.New("this invite link is invalid or has expired")
	ErrOwnerProtected     = errors.New("the original owner's account cannot be changed or removed")
	ErrAlreadyOwner       = errors.New("this account is already an owner")
	ErrNotOriginalOwner   = errors.New("only the original owner can hand over the panel")
	ErrOwnAccount         = errors.New("you cannot change your own role or remove yourself; ask another owner")
	ErrNoProjects         = errors.New("choose at least one project")
	ErrProjectsRole       = errors.New("owners and admins see every project")
)

type Service struct {
	store *store.Store
	mu    sync.Mutex // serialises setup so two requests cannot both create the owner
}

func New(s *store.Store) *Service { return &Service{store: s} }

// SetupRequired is true until the first user exists.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.store.CountUsers(ctx)
	return n == 0, err
}

// IssueSetupToken creates a one-time setup token, replacing any earlier one.
func (s *Service) IssueSetupToken(ctx context.Context) (token string, expires time.Time, err error) {
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if !required {
		return "", time.Time{}, ErrSetupDone
	}
	token = auth.NewToken()
	expires = time.Now().Add(SetupTokenTTL).UTC()
	if err = s.store.SetSetting(ctx, keySetupHash, auth.HashToken(token)); err != nil {
		return "", time.Time{}, err
	}
	if err = s.store.SetSetting(ctx, keySetupExpires, expires.Format(time.RFC3339)); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (s *Service) setupTokenValid(ctx context.Context, token string) (bool, error) {
	hash, ok, err := s.store.GetSetting(ctx, keySetupHash)
	if err != nil || !ok {
		return false, err
	}
	exp, ok, err := s.store.GetSetting(ctx, keySetupExpires)
	if err != nil || !ok {
		return false, err
	}
	expires, err := time.Parse(time.RFC3339, exp)
	if err != nil || time.Now().After(expires) {
		return false, nil
	}
	return token != "" && auth.HashToken(token) == hash, nil
}

func (s *Service) clearSetupToken(ctx context.Context) {
	_ = s.store.DeleteSetting(ctx, keySetupHash)
	_ = s.store.DeleteSetting(ctx, keySetupExpires)
}

// CompleteSetup creates the owner from the browser flow. It needs a valid setup
// token and only works while no user exists.
func (s *Service) CompleteSetup(ctx context.Context, token, email, password string) (store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return store.User{}, err
	}
	if !required {
		return store.User{}, ErrSetupDone
	}
	ok, err := s.setupTokenValid(ctx, token)
	if err != nil {
		return store.User{}, err
	}
	if !ok {
		return store.User{}, ErrBadSetupToken
	}
	u, err := s.createOwner(ctx, email, password)
	if err != nil {
		return store.User{}, err
	}
	s.clearSetupToken(ctx)
	return u, nil
}

// CreateOwner creates an owner from the CLI (no token; shell access is the proof).
func (s *Service) CreateOwner(ctx context.Context, email, password string) (store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.createOwner(ctx, email, password)
	if err != nil {
		return store.User{}, err
	}
	s.clearSetupToken(ctx)
	return u, nil
}

func (s *Service) createOwner(ctx context.Context, email, password string) (store.User, error) {
	return s.createUser(ctx, email, password, RoleOwner, store.ProjectAccess{All: true})
}

func (s *Service) createUser(ctx context.Context, email, password, role string, access store.ProjectAccess) (store.User, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return store.User{}, err
	}
	if err := checkPassword(password); err != nil {
		return store.User{}, err
	}
	if _, err := s.store.GetUserByEmail(ctx, email); err == nil {
		return store.User{}, ErrEmailTaken
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.User{}, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return store.User{}, err
	}
	return s.store.CreateMember(ctx, email, hash, role, access)
}

func invitableRole(role string) bool { return role == RoleAdmin || Limitable(role) }

// Limitable reports whether a member with this role can be limited to some projects.
func Limitable(role string) bool { return role == RoleMaintainer || role == RoleViewer }

// checkAccess refuses a choice of projects the role cannot have, or one of none.
func checkAccess(role string, access store.ProjectAccess) error {
	switch {
	case access.All:
		return nil
	case !Limitable(role):
		return ErrProjectsRole
	case len(access.IDs) == 0:
		return ErrNoProjects
	}
	return nil
}

// Invite creates a one-time link token for the email to join with the role, seeing the
// projects of access. Inviting
// the same email again replaces the earlier invite, so its old link stops working.
func (s *Service) Invite(ctx context.Context, inviterID, email, role string, access store.ProjectAccess) (store.Invite, string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return store.Invite{}, "", err
	}
	if !invitableRole(role) {
		return store.Invite{}, "", ErrInvalidRole
	}
	if err := checkAccess(role, access); err != nil {
		return store.Invite{}, "", err
	}
	if _, err := s.store.GetUserByEmail(ctx, email); err == nil {
		return store.Invite{}, "", ErrEmailTaken
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Invite{}, "", err
	}
	token := auth.NewToken()
	inv, err := s.store.SaveInvite(ctx, email, role, access, auth.HashToken(token), inviterID, time.Now().Add(InviteTTL))
	return inv, token, err
}

// InviteByToken returns the pending invite behind a link token.
func (s *Service) InviteByToken(ctx context.Context, token string) (store.Invite, error) {
	if token == "" {
		return store.Invite{}, ErrBadInvite
	}
	inv, err := s.store.InviteByToken(ctx, auth.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return store.Invite{}, ErrBadInvite
	}
	return inv, err
}

// AcceptInvite creates the invited user with the password they chose and uses up the invite.
func (s *Service) AcceptInvite(ctx context.Context, token, password string) (store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, err := s.InviteByToken(ctx, token)
	if err != nil {
		return store.User{}, err
	}
	ctx = store.WithOrg(ctx, inv.OrgID)
	u, err := s.createUser(ctx, inv.Email, password, inv.Role, inv.Access)
	if err != nil {
		return store.User{}, err
	}
	_, err = s.store.DeleteInvite(ctx, inv.ID)
	return u, err
}

// MemberChange is what UpdateMember changes; what is nil stays.
type MemberChange struct {
	Role   *string
	Access *store.ProjectAccess
}

// UpdateMember changes a member's role or the projects they see. The original owner is
// never changed, nobody becomes an owner here, and nobody changes themselves: an owner
// could otherwise lose the panel by accident. Owners and admins see every project.
func (s *Service) UpdateMember(ctx context.Context, byID, userID string, change MemberChange) (store.User, error) {
	if change.Role != nil && !invitableRole(*change.Role) {
		return store.User{}, ErrInvalidRole
	}
	u, err := s.changeable(ctx, byID, userID)
	if err != nil {
		return store.User{}, err
	}
	role, access := u.Role, store.ProjectAccess{All: u.AllProjects, IDs: u.ProjectIDs}
	if change.Role != nil {
		role = *change.Role
	}
	switch {
	case change.Access != nil:
		if err := checkAccess(role, *change.Access); err != nil {
			return store.User{}, err
		}
		access = *change.Access
	case !Limitable(role):
		access = store.ProjectAccess{All: true}
	}
	if err := s.store.UpdateMember(ctx, userID, role, access); err != nil {
		return store.User{}, err
	}
	return s.store.GetUserByID(ctx, userID)
}

// changeable is the member userID, when byID may change or remove them.
func (s *Service) changeable(ctx context.Context, byID, userID string) (store.User, error) {
	u, err := s.store.GetUserByID(ctx, userID)
	switch {
	case err != nil:
		return store.User{}, err
	case u.OriginalOwner:
		return store.User{}, ErrOwnerProtected
	case byID == userID:
		return store.User{}, ErrOwnAccount
	}
	return u, nil
}

// MakeOwner makes a member an owner beside the ones there are. The original owner stays
// out of their reach: see UpdateMember and RemoveUser.
func (s *Service) MakeOwner(ctx context.Context, userID string) (store.User, error) {
	u, err := s.store.GetUserByID(ctx, userID)
	if err != nil {
		return store.User{}, err
	}
	if u.Role == RoleOwner {
		return store.User{}, ErrAlreadyOwner
	}
	if err := s.store.UpdateMember(ctx, userID, RoleOwner, store.ProjectAccess{All: true}); err != nil {
		return store.User{}, err
	}
	return s.store.GetUserByID(ctx, userID)
}

// TransferOwnership hands the panel to another member: they become the original owner and
// the one who was it, the only one who can do this, an admin. There is one original owner
// at a time, so the two change together.
func (s *Service) TransferOwnership(ctx context.Context, ownerID, userID string) (store.User, error) {
	me, err := s.store.GetUserByID(ctx, ownerID)
	if err != nil {
		return store.User{}, err
	}
	if !me.OriginalOwner {
		return store.User{}, ErrNotOriginalOwner
	}
	if ownerID == userID {
		return store.User{}, ErrAlreadyOwner
	}
	if _, err := s.store.GetUserByID(ctx, userID); err != nil {
		return store.User{}, err
	}
	if err := s.store.TransferOwnership(ctx, ownerID, userID); err != nil {
		return store.User{}, err
	}
	return s.store.GetUserByID(ctx, userID)
}

// RemoveUser deletes a member and everything that signs them in. The original owner is
// never removed, and nobody removes themselves.
func (s *Service) RemoveUser(ctx context.Context, byID, userID string) (store.User, error) {
	u, err := s.changeable(ctx, byID, userID)
	if err != nil {
		return store.User{}, err
	}
	return u, s.store.DeleteUser(ctx, userID)
}

// ResetPassword sets a new password, signs the user out everywhere and revokes their API
// tokens: it is the recovery path, used when the account may be in other hands.
// An empty email targets the original owner.
func (s *Service) ResetPassword(ctx context.Context, email, password string) (store.User, error) {
	if err := checkPassword(password); err != nil {
		return store.User{}, err
	}
	var u store.User
	var err error
	if strings.TrimSpace(email) == "" {
		u, err = s.store.FirstOwner(ctx)
	} else {
		u, err = s.store.GetUserByEmail(ctx, strings.TrimSpace(email))
	}
	if err != nil {
		return store.User{}, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return store.User{}, err
	}
	if err := s.store.UpdateUserPassword(ctx, u.ID, hash); err != nil {
		return store.User{}, err
	}
	if err := s.store.DeleteUserAPITokens(ctx, u.ID); err != nil {
		return store.User{}, err
	}
	return u, s.store.DeleteUserSessions(ctx, u.ID)
}

// dummyHash keeps login timing the same whether or not the email exists.
var dummyHash, _ = auth.HashPassword("dummy-password-for-timing")

// Login checks credentials and returns the user.
func (s *Service) Login(ctx context.Context, email, password string) (store.User, error) {
	u, err := s.store.GetUserByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, store.ErrNotFound) {
		_, _ = auth.VerifyPassword(dummyHash, password)
		return store.User{}, ErrInvalidCredentials
	}
	if err != nil {
		return store.User{}, err
	}
	ok, err := auth.VerifyPassword(u.PasswordHash, password)
	if err != nil {
		return store.User{}, err
	}
	if !ok {
		return store.User{}, ErrInvalidCredentials
	}
	return u, nil
}

// NewSession stores a session for the user and returns the cookie token.
func (s *Service) NewSession(ctx context.Context, userID string, details ...store.SessionDetails) (token string, expires time.Time, err error) {
	token = auth.NewToken()
	expires = time.Now().Add(SessionTTL)
	return token, expires, s.store.CreateSession(ctx, userID, auth.HashToken(token), expires, details...)
}

func (s *Service) SessionUser(ctx context.Context, token string) (store.User, error) {
	return s.store.SessionUser(ctx, auth.HashToken(token))
}

func (s *Service) EndSession(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, auth.HashToken(token))
}

func normalizeEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return "", ErrInvalidEmail
	}
	return strings.ToLower(email), nil
}

// MinPassword is the shortest password accepted. Development lowers it
// (DOKYR_WEAK_PASSWORDS); set it before the service is used.
var MinPassword = 8

func checkPassword(p string) error {
	if len(p) < MinPassword || len(p) > MaxPassword {
		return ErrWeakPassword
	}
	return nil
}
