package registries

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/internal/registry"
	"app/services"
)

// Docker clients use Basic auth or a password grant, independently of the panel session.
func Token(r *web.Request) *web.Response {
	reg := services.From(r).Registry
	if reg == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	if err := r.Request.ParseForm(); err != nil {
		return web.Abort(http.StatusBadRequest)
	}
	user, password := registry.Credentials(r.Request)
	form := r.Request.Form
	token, err := reg.Token(r, user, password, form.Get("service"), form["scope"])
	if errors.Is(err, registry.ErrDenied) {
		return web.JSON(map[string]any{"errors": []map[string]string{{"code": "UNAUTHORIZED", "message": "wrong username or token"}}}).WithStatus(http.StatusUnauthorized)
	}
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusBadRequest)
	}
	return web.JSON(map[string]any{"token": token, "access_token": token, "expires_in": 300, "issued_at": time.Now().UTC().Format(time.RFC3339)})
}
