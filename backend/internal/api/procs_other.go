//go:build !linux

package api

import "syscall"

func ownGroup() *syscall.SysProcAttr { return nil }

func reap(int) {}
