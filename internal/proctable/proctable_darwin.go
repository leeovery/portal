package proctable

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// noDevice is the controlling terminal of a process with none.
const noDevice = -1

// zombie is the p_stat of a process that has exited and not been reaped.
const zombie = 5

// stopped is the p_stat of a process a signal has suspended: SSTOP.
const stopped = 4

// exiting is the p_flag bit of a process working on exiting: P_WEXIT.
const exiting = 0x2000

// execed is the p_flag bit of a process that has called exec: P_EXEC.
const execed = 0x4000

// List lists this user's processes.
func List() ([]Process, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	list := make([]Process, 0, len(procs))
	for _, p := range procs {
		list = append(list, processOf(p))
	}
	return list, nil
}

// Read reads pid, from the kernel as it is called, as List lists this user's
// processes. Unlike List, it filters by no uid: another user's pid reads too.
// It fails with ErrGone for a process that has exited or is exiting, a zombie
// among them.
func Read(pid int) (Process, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	switch {
	case err != nil:
		return Process{}, fmt.Errorf("read process %d: %w", pid, err)
	case goneFrom(procs):
		return Process{}, fmt.Errorf("read process %d: %w", pid, ErrGone)
	}
	return processOf(procs[0]), nil
}

func processOf(p unix.KinfoProc) Process {
	return Process{
		PID:             int(p.Proc.P_pid),
		PPID:            int(p.Eproc.Ppid),
		Started:         time.Unix(p.Proc.P_starttime.Unix()),
		Group:           int(p.Eproc.Pgid),
		Terminal:        p.Eproc.Tdev != noDevice,
		ForegroundGroup: int(p.Eproc.Tpgid),
		Forked:          p.Proc.P_flag&execed == 0,
		Stopped:         p.Proc.P_stat == stopped,
		Gone:            goneFrom([]unix.KinfoProc{p}),
		Command:         unix.ByteSliceToString(p.Proc.P_comm[:]),
	}
}

// ReadArgs reads pid's argv and environment. It fails with ErrGone for a
// process that has exited or is exiting, a zombie among them, and otherwise
// for another user's, or for one caught mid-exec.
func ReadArgs(pid int) (Args, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		if gone(pid) {
			err = fmt.Errorf("%w: %w", ErrGone, err)
		}
		return Args{}, fmt.Errorf("read arguments of process %d: %w", pid, err)
	}
	return parseArgs(raw)
}

// gone reports whether pid has exited or is exiting: the kernel answers
// EINVAL for kern.procargs2 of a process it no longer lists, of a zombie and
// of one on its way to being one alike.
func gone(pid int) bool {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	return err == nil && goneFrom(procs)
}

// goneFrom reports whether a kern.proc.pid listing shows a process gone:
// exited, or exiting.
func goneFrom(procs []unix.KinfoProc) bool {
	return exitedFrom(procs) || procs[0].Proc.P_flag&exiting != 0
}

// Exited reports whether pid has finished exiting: the kernel no longer lists
// it, or lists it a zombie, which holds no descriptor and no lock. A process
// still exiting has not.
func Exited(pid int) (bool, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return false, fmt.Errorf("read process %d: %w", pid, err)
	}
	return exitedFrom(procs), nil
}

// exitedFrom reports whether a kern.proc.pid listing shows a process that
// has finished exiting: not listed, or a zombie.
func exitedFrom(procs []unix.KinfoProc) bool {
	return len(procs) == 0 || procs[0].Proc.P_stat == zombie
}

// Parent is pid's parent, read from the kernel as it is called.
func Parent(pid int) (int, error) {
	p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, fmt.Errorf("read process %d: %w", pid, err)
	}
	return int(p.Eproc.Ppid), nil
}

// proc_info's calls and flavours: a process's working and root directories
// (PROC_PIDVNODEPATHINFO) and its open files (PROC_PIDLISTFDS), and one of
// those that has a path (PROC_PIDFDVNODEPATHINFO) or is a socket
// (PROC_PIDFDSOCKETINFO).
const (
	procInfoCallPIDInfo    = 2
	procInfoCallPIDFDInfo  = 3
	procPIDListFDs         = 1
	procPIDFDVnodePathInfo = 2
	procPIDFDSocketInfo    = 3
	procPIDVnodePathInfo   = 9
)

// procInfo reads flavor of pid, of its file fd for the call that reads one,
// into buf, and returns how many bytes the kernel answered: how many it might,
// for an empty buf.
func procInfo(call, pid, flavor, fd int, buf []byte) (int, error) {
	var at unsafe.Pointer
	if len(buf) > 0 {
		at = unsafe.Pointer(&buf[0])
	}
	// x/sys wraps no proc_info and the module has no cgo for libproc's
	// proc_pidinfo, so this traps into the kernel by syscall number, which
	// Apple doesn't promise to keep. Proven by experiment on macOS 27 to read
	// a live process's directory, input and sockets and refuse launchd's with
	// EPERM; TestCwd, TestReadsTerminal and TestConnections hold it to that on
	// every run.
	n, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, uintptr(call), uintptr(pid), uintptr(flavor), uintptr(fd), uintptr(at), uintptr(len(buf))) //nolint:staticcheck // no libSystem wrapper exists without cgo; the direct call is proven by experiment, above
	if errno != 0 {
		return 0, errno
	}
	return int(n), nil
}

// unreadable words err, why what of pid couldn't be read, as ErrGone for a
// process that has exited or is exiting.
func unreadable(what string, pid int, err error) error {
	if gone(pid) {
		err = fmt.Errorf("%w: %w", ErrGone, err)
	}
	return fmt.Errorf("read the %s of process %d: %w", what, pid, err)
}

// vnodeInfoSize is the size of a struct vnode_info, which comes before each
// path in a struct proc_vnodepathinfo.
const vnodeInfoSize = 152

// vnodePathInfo is a struct proc_vnodepathinfo: two struct vnode_info_path,
// the working directory's then the root's, each a struct vnode_info and a
// NUL-terminated path of up to MAXPATHLEN bytes.
type vnodePathInfo [2 * (vnodeInfoSize + unix.PathMax)]byte

// Cwd reads pid's current working directory, from the kernel as it is
// called. It fails with ErrGone for a process that has exited or is exiting,
// a zombie among them, and otherwise for another user's.
func Cwd(pid int) (string, error) {
	var info vnodePathInfo
	n, err := procInfo(procInfoCallPIDInfo, pid, procPIDVnodePathInfo, 0, info[:])
	switch {
	case err != nil:
		return "", unreadable("directory", pid, err)
	case n != len(info):
		return "", fmt.Errorf("read the directory of process %d: the kernel answered %d bytes, want %d", pid, n, len(info))
	}
	return unix.ByteSliceToString(info[vnodeInfoSize : vnodeInfoSize+unix.PathMax]), nil
}

// fileInfoSize is the size of a struct proc_fileinfo, which comes first in what
// the kernel answers of one open file.
const fileInfoSize = 24

// vnodeFilePath is a struct vnode_fdinfowithpath: a struct proc_fileinfo, then
// a struct vnode_info_path.
type vnodeFilePath [fileInfoSize + vnodeInfoSize + unix.PathMax]byte

// terminalPath begins the path of every terminal a person's program runs on:
// /dev/tty, each process's own, and those of each one's name, as /dev/ttys012.
// The console and a serial line called out on have others, and count as none.
const terminalPath = "/dev/tty"

// ReadsTerminal reports whether pid's standard input is a terminal, from the
// kernel as it is called. It fails as Cwd does.
func ReadsTerminal(pid int) (bool, error) {
	var info vnodeFilePath
	n, err := procInfo(procInfoCallPIDFDInfo, pid, procPIDFDVnodePathInfo, unix.Stdin, info[:])
	switch {
	// A pipe, a socket or none at all, which have no path.
	case errors.Is(err, unix.EBADF):
		return false, nil
	case err != nil:
		return false, unreadable("input", pid, err)
	case n != len(info):
		return false, fmt.Errorf("read the input of process %d: the kernel answered %d bytes, want %d", pid, n, len(info))
	}
	return strings.HasPrefix(unix.ByteSliceToString(info[fileInfoSize+vnodeInfoSize:]), terminalPath), nil
}

// A struct proc_fdinfo is a file's descriptor and its kind, each an int32, the
// kind of a socket's PROX_FDTYPE_SOCKET.
const (
	fdInfoSize   = 8
	fdKindOffset = 4
	fdKindSocket = 2
)

// What Connections reads of a struct socket_fdinfo: the socket's kind, which is
// SOCKINFO_UN for a Unix one, and unsi_caddr, a union of a sockaddr_un and
// SOCK_MAXADDRLEN bytes: a length, a family, then the path.
const (
	socketInfoSize     = 792
	socketKindOffset   = 256
	socketKindUnix     = 3
	peerAddressOffset  = 535
	peerAddressSize    = 255
	addressPathsOffset = 2
)

// Connections reads the Unix sockets pid is connected to, from the kernel as
// it is called: for each connection it holds, the path its other end was bound
// to, whether a file still stands there or not. A connection whose other end is
// closed, or was bound to no path, as a client's own and both of a pair's are,
// is none. It fails as Cwd does.
func Connections(pid int) ([]string, error) {
	files, err := openFiles(pid)
	if err != nil {
		return nil, unreadable("connections", pid, err)
	}
	var paths []string
	var info [socketInfoSize]byte
	for file := range slices.Chunk(files, fdInfoSize) {
		if binary.NativeEndian.Uint32(file[fdKindOffset:]) != fdKindSocket {
			continue
		}
		fd := int(int32(binary.NativeEndian.Uint32(file)))
		// One closed since it was listed fails its read.
		n, err := procInfo(procInfoCallPIDFDInfo, pid, procPIDFDSocketInfo, fd, info[:])
		if err != nil || n != len(info) || binary.NativeEndian.Uint32(info[socketKindOffset:]) != socketKindUnix {
			continue
		}
		peer := info[peerAddressOffset : peerAddressOffset+peerAddressSize]
		if path := unix.ByteSliceToString(peer[addressPathsOffset:]); path != "" {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// openFiles is a struct proc_fdinfo for each file pid has open. The kernel
// fills what it is given, so a buffer it filled may have cut the list short.
func openFiles(pid int) ([]byte, error) {
	size, err := procInfo(procInfoCallPIDInfo, pid, procPIDListFDs, 0, nil)
	if err != nil {
		return nil, err
	}
	for {
		buf := make([]byte, size+fdInfoSize)
		n, err := procInfo(procInfoCallPIDInfo, pid, procPIDListFDs, 0, buf)
		if err != nil {
			return nil, err
		}
		if n < len(buf) {
			return buf[:n-n%fdInfoSize], nil
		}
		size *= 2
	}
}
