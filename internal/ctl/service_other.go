//go:build !linux && !windows

package ctl

import "errors"

func NewService() Service { return unsupportedService{} }

func NewServiceAt(string) Service { return NewService() }

type unsupportedService struct{ Service }

func (unsupportedService) Name() string { return "unsupported" }

var errUnsupported = errors.New("owohostctl supports Linux and Windows only")
