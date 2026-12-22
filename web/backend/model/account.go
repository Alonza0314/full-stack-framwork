package model

type RequestLogin struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// ResponseLogin answers a sign-in or refresh. The tokens are never in the
// body: they go in HttpOnly cookies (see internal/session.go).
type ResponseLogin struct {
	Message  string `json:"message"`
	Username string `json:"username,omitempty"`
}

// ResponseMe is the signed-in account.
type ResponseMe struct {
	Username string `json:"username"`
}

// Session is a freshly issued pair of sign-in tokens for Subject (the
// username). Internal: the backend puts it in cookies.
type Session struct {
	Subject      string
	AccessToken  string
	RefreshToken string
}
