package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&Inspire{},
	&ResetPassword{},
	&SetupToken{},
	&OwnerCreate{},
	&PanelVersion{},
	&Update{},
}
