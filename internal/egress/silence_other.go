//go:build !linux

package egress

import "syscall"

// lastWords is Linux's alone; the gateway runs nowhere else, only the control
// plane builds there.
func lastWords(syscall.RawConn) (unacked, bool) { return unacked{}, false }
