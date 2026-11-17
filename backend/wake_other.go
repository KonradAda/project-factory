//go:build !windows

package main

import "errors"

var errWakeUnsupported = errors.New("budzik dostępny tylko na Windows")
