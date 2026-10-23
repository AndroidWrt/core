package main

import (
	"errors"
	"net/http"
)

// User-visible messages are always returned as a code and translated by the frontend into the current language;
// detail carries only technical details (command output, underlying errors) and is not translated.

// codedErr is an error carrying an error code
type codedErr struct {
	Code   string
	Detail string
}

func (e *codedErr) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

func cerr(code, detail string) error { return &codedErr{Code: code, Detail: detail} }

// failCode returns {error: code, detail}
func failCode(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, map[string]string{"error": code, "detail": detail})
}

// failErr reuses err's code if it has one, otherwise uses the fallback code, with err's text as detail
func failErr(w http.ResponseWriter, status int, fallback string, err error) {
	var ce *codedErr
	if errors.As(err, &ce) {
		failCode(w, status, ce.Code, ce.Detail)
		return
	}
	failCode(w, status, fallback, err.Error())
}

// result returns {result: code, params}
func result(w http.ResponseWriter, code string, params map[string]interface{}) {
	if params == nil {
		params = map[string]interface{}{}
	}
	ok(w, map[string]interface{}{"result": code, "params": params})
}
