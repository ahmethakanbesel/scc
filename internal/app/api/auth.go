package api

import (
	"time"

	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/public"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/auth"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/auth"
)

var (
	_ service.SessionStore = (*repository.SessionStore)(nil)
	_ service.MemberStore  = (*repository.MemberStore)(nil)
)

func authHandlers(db *pg.DB, sessionTTL time.Duration, now func() time.Time) httpapi.AuthHandlers {
	return httpapi.NewAuthHandlers(service.NewSessions(repository.NewSessionStore(db), sessionTTL, now), service.NewMemberService(repository.NewMemberStore(db)))
}
