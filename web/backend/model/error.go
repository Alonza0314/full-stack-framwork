package model

type ErrorDetail struct {
	HttpStatus int
	Detail     string
}

// ResponseMessage is the body of every error answer: {"message": "..."}.
type ResponseMessage struct {
	Message string `json:"message"`
}
