package public

import service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/auth"

// AuthHandlers are the sign-in, session and member use cases the server needs.
type AuthHandlers struct {
	auth    *service.Sessions
	members *service.MemberService
}

// NewAuthHandlers returns the auth handler set.
func NewAuthHandlers(auth *service.Sessions, members *service.MemberService) AuthHandlers {
	return AuthHandlers{auth: auth, members: members}
}
