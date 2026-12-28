package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const inetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// proxyBackup stores the WinINet proxy values that existed before Mist turned
// the system proxy on, so they can be restored exactly.
type proxyBackup struct {
	ProxyEnable uint32 `json:"proxy_enable"`
	ProxyServer string `json:"proxy_server"`
}

func proxyBackupPath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sysproxy_backup.json"), nil
}

func readProxySettings() (proxyBackup, error) {
	var b proxyBackup
	k, err := registry.OpenKey(registry.CURRENT_USER, inetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return b, err
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("ProxyEnable"); err == nil {
		b.ProxyEnable = uint32(v)
	}
	if v, _, err := k.GetStringValue("ProxyServer"); err == nil {
		b.ProxyServer = v
	}
	return b, nil
}

func writeProxyValues(enable uint32, server string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, inetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetDWordValue("ProxyEnable", enable); err != nil {
		return err
	}
	if server == "" {
		_ = k.DeleteValue("ProxyServer")
	} else if err := k.SetStringValue("ProxyServer", server); err != nil {
		return err
	}
	notifyWinInet()
	return nil
}

func notifyWinInet() {
	wininet := syscall.NewLazyDLL("wininet.dll")
	proc := wininet.NewProc("InternetSetOptionW")
	_, _, _ = proc.Call(0, 39, 0, 0) // INTERNET_OPTION_SETTINGS_CHANGED
	_, _, _ = proc.Call(0, 37, 0, 0) // INTERNET_OPTION_REFRESH
}

// EnableSystemProxy points the Windows system proxy at 127.0.0.1:port. The
// previous values are saved once so DisableSystemProxy can restore them.
func EnableSystemProxy(port int) error {
	bp, err := proxyBackupPath()
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(bp); errors.Is(statErr, os.ErrNotExist) {
		cur, err := readProxySettings()
		if err != nil {
			return err
		}
		raw, _ := json.MarshalIndent(cur, "", "  ")
		if err := atomicWrite(bp, raw); err != nil {
			return err
		}
	}
	return writeProxyValues(1, fmt.Sprintf("127.0.0.1:%d", port))
}

// DisableSystemProxy restores the values saved by EnableSystemProxy.
func DisableSystemProxy() error {
	bp, err := proxyBackupPath()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(bp)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var b proxyBackup
	if err := json.Unmarshal(raw, &b); err != nil {
		return err
	}
	if err := writeProxyValues(b.ProxyEnable, b.ProxyServer); err != nil {
		return err
	}
	_ = os.Remove(bp)
	return nil
}

// ClearStaleSystemProxy disables the WinINet proxy when it still points at a
// local Mist address but no backup file exists (for example after an unclean
// exit). Without this the user could be left without internet access.
func ClearStaleSystemProxy(port int) {
	cur, err := readProxySettings()
	if err != nil || cur.ProxyEnable == 0 {
		return
	}
	want := fmt.Sprintf("127.0.0.1:%d", port)
	if cur.ProxyServer == want || strings.HasPrefix(cur.ProxyServer, "127.0.0.1:") {
		_ = writeProxyValues(0, cur.ProxyServer)
	}
}

// RefreshSystemProxy re-points an already enabled system proxy at a new port.
func RefreshSystemProxy(port int) error {
	bp, err := proxyBackupPath()
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(bp); statErr != nil {
		return nil
	}
	return writeProxyValues(1, fmt.Sprintf("127.0.0.1:%d", port))
}
