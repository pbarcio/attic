//go:build !linux

package app

import "errors"

func Cage(string, string, []string) error { return errors.New("only on Linux") }

func caged() bool { return false }
