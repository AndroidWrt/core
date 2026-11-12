// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package sys

import "errors"

// User-visible messages are always returned as a code and translated by the frontend into the current language;
// detail carries only technical details (command output, underlying errors) and is not translated.

// CodedErr is an error carrying an error code
type CodedErr struct {
	Code   string
	Detail string
}

func (e *CodedErr) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

func Cerr(code, detail string) error { return &CodedErr{Code: code, Detail: detail} }

func ErrCode(err error) string {
	var ce *CodedErr
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}
