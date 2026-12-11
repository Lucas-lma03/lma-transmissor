//go:build !windows

package main

import "syscall"

func processoSolto() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
