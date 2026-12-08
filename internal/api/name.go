package api

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxNameRunes = 40

var (
	ErrNameEmpty        = errors.New("enter your name")
	ErrNameTooLong      = errors.New("use a name of at most 40 characters")
	ErrNameControlChars = errors.New("a name cannot contain control characters")
	ErrNameIsEmail      = errors.New("that looks like an email address: enter your name, or join with --email for a roster session")
)

func CleanName(raw string) (string, error) {
	if strings.ContainsFunc(raw, unicode.IsControl) {
		return "", ErrNameControlChars
	}
	name := collapseSpaces(raw)
	switch {
	case name == "":
		return "", ErrNameEmpty
	case utf8.RuneCountInString(name) > MaxNameRunes:
		return "", ErrNameTooLong
	case LooksLikeEmail(name):
		return "", ErrNameIsEmail
	}
	return name, nil
}

func NameKey(name string) string {
	return strings.ToLower(collapseSpaces(name))
}

func LooksLikeEmail(value string) bool {
	return strings.Contains(value, "@") && !strings.ContainsFunc(value, unicode.IsSpace)
}

func collapseSpaces(value string) string {
	return strings.Join(strings.Fields(value), " ")
}
