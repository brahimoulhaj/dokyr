package activity

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

const pageSize = 25

type Query struct {
	Q       string `json:"q"`
	Group   string `json:"group"`
	Actor   string `json:"actor"`
	Period  string `json:"period"`
	Outcome string `json:"outcome"`
	Page    int    `json:"page"`
}

type EventItem struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	TargetName string    `json:"target_name"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

func Index(r *web.Request) *web.Response {
	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	if len(q.Q) > 200 {
		q.Q = q.Q[:200]
	}

	page := max(q.Page, 1)
	if page > 100000 {
		page = 100000
	}

	group := "all"
	if _, ok := store.EventGroups[q.Group]; ok {
		group = q.Group
	}
	actor := "all"
	if q.Actor == "people" || q.Actor == "system" {
		actor = q.Actor
	}
	outcome := "all"
	if q.Outcome == "failures" {
		outcome = "failures"
	}
	period := "all"
	var since time.Time
	now := date.Now(r)
	switch q.Period {
	case "24h":
		period = "24h"
		since = now.Add(-24 * time.Hour)
	case "7d":
		period = "7d"
		since = now.Add(-7 * 24 * time.Hour)
	case "30d":
		period = "30d"
		since = now.Add(-30 * 24 * time.Hour)
	}

	eq := store.EventQuery{
		Text:     q.Q,
		Failures: outcome == "failures",
		Since:    since,
		Offset:   (page - 1) * pageSize,
		Limit:    pageSize,
	}
	if group != "all" {
		eq.Group = group
	}
	if actor != "all" {
		eq.Actor = actor
	}

	raw, total, err := services.Store(r).SearchEvents(r, eq)
	if err != nil {
		return web.Fail(err)
	}
	events := make([]EventItem, len(raw))
	for i, e := range raw {
		events[i] = EventItem{
			ID:         e.ID,
			Actor:      e.Actor,
			Action:     e.Action,
			TargetType: e.TargetType,
			TargetID:   e.TargetID,
			TargetName: e.TargetName,
			Detail:     e.Detail,
			CreatedAt:  e.CreatedAt,
		}
	}

	return inertia.Render("Activity", inertia.Props{
		"events": events,
		"total":  total,
		"page":   page,
		"size":   pageSize,
		"filters": inertia.Props{
			"q":       q.Q,
			"group":   group,
			"actor":   actor,
			"period":  period,
			"outcome": outcome,
		},
	})
}
