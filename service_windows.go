package main

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// legacyServiceName is the fixed name used by older builds. New installs get
// a random generic service name stored in the data directory so the service
// list does not carry a fixed "Mist" signature.
const legacyServiceName = "MistService"

func serviceNamePath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "service.name"), nil
}

func validServiceName(name string) bool {
	if len(name) < 4 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func generateServiceName() string {
	b := make([]byte, 3)
	if _, err := crand.Read(b); err != nil {
		return "NetHelper" + time.Now().Format("150405")
	}
	return "NetHelper" + hex.EncodeToString(b)
}

// currentServiceName returns the name this data directory's service was
// installed under, falling back to the historic fixed name.
func currentServiceName() string {
	if p, err := serviceNamePath(); err == nil {
		if raw, err := os.ReadFile(p); err == nil {
			if n := strings.TrimSpace(string(raw)); validServiceName(n) {
				return n
			}
		}
	}
	return legacyServiceName
}

func writeServiceNameFile(name string) error {
	p, err := serviceNamePath()
	if err != nil {
		return err
	}
	return atomicWrite(p, []byte(name+"\n"))
}

// installMistService registers Mist as an auto-start Windows service running
// as LocalSystem with the current user's data directory as --home. Needs an
// elevated process.
// serviceInstallDir returns the protected per-service bundle directory under
// ProgramData (SYSTEM + Administrators only). The service runs a copy of the
// binary from there, so a user-writable install directory cannot be swapped
// out to gain SYSTEM execution at the next service start.
func programDataDir() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return base
}

func serviceInstallDir(name string) string {
	return filepath.Join(programDataDir(), name)
}

// findInstalledService resolves the service name to uninstall. It prefers the
// name stored in the current data directory, then the legacy fixed name, and
// finally any ProgramData service bundle. That way `--uninstall-service`
// works even when it is not given the same --home used at install time.
func findInstalledService(m *mgr.Mgr) (string, *mgr.Service) {
	var candidates []string
	seen := map[string]bool{}
	add := func(name string) {
		if validServiceName(name) && !seen[name] {
			seen[name] = true
			candidates = append(candidates, name)
		}
	}
	add(currentServiceName())
	add(legacyServiceName)
	if entries, err := os.ReadDir(programDataDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() || !validServiceName(e.Name()) {
				continue
			}
			exe := filepath.Join(programDataDir(), e.Name(), e.Name()+".exe")
			if st, statErr := os.Stat(exe); statErr == nil && !st.IsDir() {
				add(e.Name())
			}
		}
	}
	for _, name := range candidates {
		if s, err := m.OpenService(name); err == nil {
			return name, s
		}
	}
	return "", nil
}

const privateServiceDirSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

func hardenPrivateDir(path string) error {
	sd, err := windows.SecurityDescriptorFromString(privateServiceDirSDDL)
	if err != nil {
		return fmt.Errorf("build service directory ACL: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read service directory DACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil); err != nil {
		return fmt.Errorf("apply service directory ACL to %s: %w", path, err)
	}
	return nil
}

func copyFileForService(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// stageServiceBundle copies the running Mist binary (and wintun.dll when
// present) into a ProgramData directory locked to SYSTEM/Administrators and
// returns the staged executable path.
func stageServiceBundle(name string) (string, error) {
	srcExe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := serviceInstallDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create service directory %s: %w", dir, err)
	}
	if err := hardenPrivateDir(dir); err != nil {
		return "", err
	}
	target := filepath.Join(dir, name+".exe")
	if err := copyFileForService(srcExe, target, 0o700); err != nil {
		return "", fmt.Errorf("stage service binary: %w", err)
	}
	srcDir := filepath.Dir(srcExe)
	for _, extra := range []string{"wintun.dll", "wintun-LICENSE.txt"} {
		src := filepath.Join(srcDir, extra)
		if _, statErr := os.Stat(src); statErr != nil {
			continue
		}
		if err := copyFileForService(src, filepath.Join(dir, extra), 0o600); err != nil {
			return "", fmt.Errorf("stage %s: %w", extra, err)
		}
	}
	return target, nil
}

func removeServiceBundle(name string) {
	if !validServiceName(name) || name == legacyServiceName {
		return
	}
	dir := serviceInstallDir(name)
	if filepath.Base(dir) != name {
		return
	}
	if _, err := os.Stat(dir); err == nil {
		_ = os.RemoveAll(dir)
	}
}

func installMistService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager (run as administrator): %w", err)
	}
	defer m.Disconnect()
	if s, err := m.OpenService(legacyServiceName); err == nil {
		s.Close()
		return errors.New("a Mist service is already installed (MistService)")
	}
	name := ""
	if p, err := serviceNamePath(); err == nil {
		if raw, err := os.ReadFile(p); err == nil {
			if n := strings.TrimSpace(string(raw)); validServiceName(n) {
				name = n
			}
		}
	}
	if name == "" {
		name = generateServiceName()
	}
	if s, err := m.OpenService(name); err == nil {
		s.Close()
		return errors.New("Mist service is already installed: " + name)
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	exe, err := stageServiceBundle(name)
	if err != nil {
		return err
	}
	s, err := m.CreateService(name, exe, mgr.Config{
		DisplayName: "Network Connectivity Helper",
		Description: "Maintains local network routing and helper services",
		StartType:   mgr.StartAutomatic,
	}, "--service", "--home", dir, "--silent")
	if err != nil {
		removeServiceBundle(name)
		return err
	}
	defer s.Close()
	if err := writeServiceNameFile(name); err != nil {
		_ = s.Delete()
		removeServiceBundle(name)
		return err
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("service created but failed to start: %w", err)
	}
	return nil
}

// uninstallMistService stops and removes the service if present.
func uninstallMistService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager (run as administrator): %w", err)
	}
	defer m.Disconnect()
	name, s := findInstalledService(m)
	if s == nil {
		return errors.New("Mist service is not installed")
	}
	defer s.Close()
	if _, err := s.Control(svc.Stop); err == nil {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			st, qerr := s.Query()
			if qerr != nil || st.State == svc.Stopped {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	if err := s.Delete(); err != nil {
		return err
	}
	removeServiceBundle(name)
	if p, e := serviceNamePath(); e == nil {
		_ = os.Remove(p)
	}
	return nil
}

func runAsService() error {
	return svc.Run(currentServiceName(), &mistWinService{})
}

type mistWinService struct{}

func (m *mistWinService) Execute(args []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	stopCh := make(chan struct{})
	errCh := make(chan error, 1)
	go func() { errCh <- runHeadlessService(stopCh) }()
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		c := <-requests
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			close(stopCh)
			select {
			case <-errCh:
			case <-time.After(5 * time.Second):
			}
			changes <- svc.Status{State: svc.Stopped}
			return false, 0
		}
	}
}

// runHeadlessService hosts the local UI and (when AutoConnect is on) the core
// without tray icon or browser window.
func runHeadlessService(stopCh <-chan struct{}) error {
	setupLogFile()
	cfg := loadConfig()
	normalizeConfig(&cfg)
	addr := fmt.Sprintf("127.0.0.1:%d", cfg.UIPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("service: listen %s: %v", addr, err)
		return err
	}
	app, err := NewApp(cfg)
	if err != nil {
		_ = ln.Close()
		log.Printf("service: init: %v", err)
		return err
	}
	// The service runs as LocalSystem: never execute JS overrides from the
	// user-writable data directory, and publish the UI token via the
	// ACL-protected token file only.
	app.serviceMode = true
	if err := writeUITokenFile(app.token); err != nil {
		log.Printf("service: write ui token file: %v", err)
	}
	app.quit = func() { app.stopCore() }
	server := &http.Server{Handler: app.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("service ui stopped: %v", err)
		}
	}()
	if cfg.AutoConnect {
		if err := app.startCore(); err != nil {
			log.Printf("service auto connect failed: %v", err)
		}
	}
	log.Printf("Mist service UI listening at http://%s/", addr)
	<-stopCh
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	app.stopCore()
	removeUITokenFile()
	log.Printf("Mist service stopped")
	return nil
}
