package factories

import (
	"sync"
	"time"

	"go.laravel.com/factory"

	"app/internal/auth"
	"app/models"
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

var User = factory.New(func(fake *factory.Faker) models.User {
	now := time.Now().UTC().Format(time.RFC3339)

	return models.User{
		Email:        fake.Unique().Email(),
		PasswordHash: passwordHash(),
		Role:         models.Owner,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
})

func Maintainer(_ *factory.Faker, user *models.User) {
	user.Role = models.Maintainer
}
