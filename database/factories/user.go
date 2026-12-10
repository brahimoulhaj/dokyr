package factories

import (
	"context"
	"sync"
	"time"

	"go.laravel.com/factory"

	"app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
)

// Hashing at the panel's real cost takes a moment, so every factory user shares one hash
// of "password".
var passwordHash = sync.OnceValue(func() string {
	hash, err := auth.HashPassword("password")
	if err != nil {
		panic(err)
	}

	return hash
})

// Teamless is a user who belongs to no organisation yet.
var Teamless = factory.New(func(fake *factory.Faker) models.User {
	now := fake.Now().UTC().Format(time.RFC3339)

	return models.User{
		Email:        fake.Unique().Email(),
		PasswordHash: passwordHash(),
		Role:         models.Owner,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
})

// User is a member of the default organisation, with their role there.
var User = Teamless.AfterCreating(func(ctx context.Context, user *models.User) error {
	return services.Store(ctx).AddMember(ctx, store.DefaultOrgID, user.ID, string(user.Role))
})

func Admin(_ *factory.Faker, user *models.User) {
	user.Role = models.Admin
}

func Maintainer(_ *factory.Faker, user *models.User) {
	user.Role = models.Maintainer
}

func PlatformAdmin(_ *factory.Faker, user *models.User) {
	user.PlatformAdmin = true
}
