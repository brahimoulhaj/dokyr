package routes

import (
	"errors"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
)

func Channels(channel *routing.Channels) {
	channel.Private("teams.{org}", authorizeTeam)
}

func authorizeTeam(r *web.Request, user *models.User) (bool, error) {
	orgID := r.PathValue("org")
	if orgID == "" {
		return false, nil
	}

	panelUser := store.User{
		ID:            user.ID,
		Email:         user.Email,
		PasswordHash:  user.PasswordHash,
		Role:          string(user.Role),
		PlatformAdmin: user.PlatformAdmin,
	}
	_, _, err := services.Accounts(r).ActAs(r, panelUser, orgID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return true, nil
}
