package main

import (
	"encoding/base64"
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Files sealed with sealBytes start with this marker followed by the base64
// encoded DPAPI blob. JSON files without the marker (older builds) are still
// accepted and are upgraded on the next save.
const sealPrefix = "MISTSEAL1\n"

// CRYPTPROTECT_LOCAL_MACHINE: machine-scoped blob, readable by both the tray
// app and the LocalSystem service from the same data directory.
const cryptProtectLocalMachine = 0x4

func dataBlobFor(b []byte) *windows.DataBlob {
	blob := &windows.DataBlob{Size: uint32(len(b))}
	if len(b) > 0 {
		blob.Data = &b[0]
	}
	return blob
}

// sealBytes encrypts data with Windows DPAPI (machine scope so both the tray
// app and the LocalSystem service can unprotect the same data directory).
// Machine scope ties the blob to this Windows installation: copied files are
// useless elsewhere, while the directory ACL remains the access boundary.
func sealBytes(plain []byte) ([]byte, error) {
	var out windows.DataBlob
	flags := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN | cryptProtectLocalMachine)
	if err := windows.CryptProtectData(dataBlobFor(plain), nil, nil, 0, nil, flags, &out); err != nil {
		return nil, errors.New("DPAPI protect failed: " + err.Error())
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	enc := make([]byte, out.Size)
	copy(enc, unsafe.Slice(out.Data, out.Size))
	return []byte(sealPrefix + base64.StdEncoding.EncodeToString(enc) + "\n"), nil
}

// openSealed decrypts a DPAPI-sealed file. Plaintext JSON from older builds is
// returned unchanged.
func openSealed(raw []byte) ([]byte, error) {
	s := string(raw)
	if !strings.HasPrefix(s, sealPrefix) {
		return raw, nil
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(s, sealPrefix)))
	if err != nil {
		return nil, errors.New("sealed file is corrupted")
	}
	var out windows.DataBlob
	flags := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN | cryptProtectLocalMachine)
	if err := windows.CryptUnprotectData(dataBlobFor(blob), nil, nil, 0, nil, flags, &out); err != nil {
		return nil, errors.New("DPAPI unprotect failed: " + err.Error())
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	plain := make([]byte, out.Size)
	copy(plain, unsafe.Slice(out.Data, out.Size))
	return plain, nil
}
