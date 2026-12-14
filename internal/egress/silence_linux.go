package egress

import (
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// lastWords asks the kernel about a connection; ok is false once it is closed.
func lastWords(c syscall.RawConn) (u unacked, ok bool) {
	var info *unix.TCPInfo
	var err error
	if cerr := c.Control(func(fd uintptr) { info, err = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO) }); cerr != nil || err != nil {
		return unacked{}, false
	}
	// An end whose window is shut is asked again and again too, and answers.
	return unacked{resent: info.Unacked > 0 && info.Retransmits > 0 && info.Snd_wnd > 0,
		heard: time.Duration(info.Last_ack_recv) * time.Millisecond}, true
}
