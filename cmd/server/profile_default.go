//go:build !localr2

package main

import (
	"errors"
	"os"

	"github.com/bba70/blogs/internal/config"
)

func serverConfig() (*config.Config, error) {
	// A mistyped local invocation must not fall through to automatic startup.
	if len(os.Args) != 1 {
		return nil, errors.New("unexpected server arguments")
	}
	return config.Load()
}
