package project

import (
	"encoding/binary"
	"errors"
	"unsafe"

	"golang.org/x/sys/unix"
)

// attrList is a struct attrlist.
type attrList struct {
	count, _                     uint16
	common, vol, dir, file, fork uint32
}

// A getattrlist reply of the one attribute asked for: the reply's length, then
// where the path starts, from here, and its length, its NUL counted.
const (
	pathOffsetAt = 4
	pathLengthAt = 8
	pathRoomFrom = 12
)

var errMalformedReply = errors.New("the disk's answer makes no sense")

// asSpelledOnDisk is path, one that exists, with the case the disk stores it
// in: most Macs' volumes find /code by /Code, and hold only one of them. A path
// the disk can't be asked about is returned as it is.
func asSpelledOnDisk(path string) string {
	if spelled, err := spelledPath(path); err == nil {
		return spelled
	}
	return path
}

// spelledPath is the path the disk has for what is at path, reached by its name or by
// its file id.
func spelledPath(path string) (string, error) {
	name, err := unix.BytePtrFromString(path)
	if err != nil {
		return "", err
	}
	asked := attrList{count: unix.ATTR_BIT_MAP_COUNT, common: unix.ATTR_CMN_FULLPATH}
	var reply [pathRoomFrom + unix.PathMax]byte
	// x/sys wraps no getattrlist. It opens nothing, so it needs no permission
	// to read the directory and asks macOS for none.
	_, _, errno := unix.Syscall6(unix.SYS_GETATTRLIST, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&asked)), uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)), 0, 0) //nolint:staticcheck // no libSystem wrapper exists without cgo; TestIndexGroup_ComparesFoldersAsTheDiskDoes holds it to its answer
	if errno != 0 {
		return "", errno
	}
	start := pathOffsetAt + int(binary.NativeEndian.Uint32(reply[pathOffsetAt:]))
	end := start + int(binary.NativeEndian.Uint32(reply[pathLengthAt:]))
	if start < pathRoomFrom || end <= start || end > len(reply) {
		return "", errMalformedReply
	}
	return unix.ByteSliceToString(reply[start:end]), nil
}
