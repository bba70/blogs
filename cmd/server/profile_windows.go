//go:build localr2 && windows

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/bba70/blogs/internal/config"
)

// Explicit source gate. No CLI, environment variable or settings file can
// enable the reviewed draft until this constant is changed and rebuilt.
const allowLocalR2 = false

var errLocalDisabled = errors.New("local R2 disabled or configuration incomplete")

func serverConfig() (*config.Config, error) {
	if !allowLocalR2 || len(os.Args) != 2 || os.Args[1] != "--local-r2" {
		return nil, errLocalDisabled
	}
	base := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(base) {
		return nil, errLocalDisabled
	}
	raw, err := os.ReadFile(filepath.Join(base, "Blogs", "local-r2.json"))
	var opts struct {
		Enabled        bool   `json:"enabled"`
		Target         string `json:"credential_target"`
		Endpoint       string `json:"endpoint"`
		Bucket         string `json:"bucket"`
		Region         string `json:"region"`
		DriveProxyPort uint16 `json:"drive_proxy_port"`
	}
	if err != nil || json.Unmarshal(raw, &opts) != nil || !opts.Enabled ||
		opts.Bucket != "bba70-blog-media" || opts.Region != "auto" ||
		strings.TrimSpace(opts.Target) == "" || strings.ContainsAny(opts.Target, "<>\r\n\x00") ||
		!regexp.MustCompile(`^https://[a-f0-9]{32}\.r2\.cloudflarestorage\.com$`).MatchString(opts.Endpoint) {
		return nil, errLocalDisabled
	}
	cfg, err := config.LoadLocalMedia()
	if err != nil {
		return nil, errLocalDisabled
	}
	cfg.Media.R2Endpoint = opts.Endpoint
	cfg.Media.R2Bucket = opts.Bucket
	cfg.Media.R2Region = opts.Region
	// The Drive fetcher is separate from the R2 transport. Only accept loopback.
	if opts.DriveProxyPort != 0 {
		cfg.Media.ProxyURL = "http://127.0.0.1:" + strconv.Itoa(int(opts.DriveProxyPort))
	}
	cfg.Media.LocalCredentials = func() (string, string, error) { return localCredential(opts.Target) }
	return cfg, nil
}

// CREDENTIALW. The generic credential must use UserName for the access ID
// and a UTF-16LE text blob for the secret. No enumeration or fallback.
type credentialW struct {
	flags, kind     uint32
	target, comment *uint16
	written         syscall.Filetime
	size            uint32
	blob            *uint16
	persist, count  uint32
	attributes      uintptr
	alias, user     *uint16
}

func localCredential(target string) (string, string, error) {
	if !allowLocalR2 {
		return "", "", errLocalDisabled
	}
	name, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return "", "", errLocalDisabled
	}
	dll := syscall.NewLazyDLL("advapi32.dll")
	read, free := dll.NewProc("CredReadW"), dll.NewProc("CredFree")
	if read.Find() != nil || free.Find() != nil {
		return "", "", errLocalDisabled
	}
	var c *credentialW
	ok, _, _ := read.Call(uintptr(unsafe.Pointer(name)), 1, 0, uintptr(unsafe.Pointer(&c)))
	if ok == 0 || c == nil {
		return "", "", errLocalDisabled
	}
	defer free.Call(uintptr(unsafe.Pointer(c)))
	if c.kind != 1 || c.user == nil || c.blob == nil || c.size == 0 || c.size > 2560 || c.size%2 != 0 {
		return "", "", errLocalDisabled
	}
	blob := unsafe.Slice(c.blob, c.size/2)
	defer clear(blob)
	if blob[len(blob)-1] == 0 {
		blob = blob[:len(blob)-1]
	}
	for _, v := range blob {
		if v < 33 || v > 126 {
			return "", "", errLocalDisabled
		}
	}
	var id []uint16
	for i := 0; i <= 256; i++ {
		v := *(*uint16)(unsafe.Add(unsafe.Pointer(c.user), 2*i))
		if v == 0 {
			break
		}
		if i == 256 || v < 33 || v > 126 {
			return "", "", errLocalDisabled
		}
		id = append(id, v)
	}
	if len(id) == 0 || len(blob) == 0 {
		return "", "", errLocalDisabled
	}
	return syscall.UTF16ToString(id), syscall.UTF16ToString(blob), nil
}
