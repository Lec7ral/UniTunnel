//go:build windows

package sysproxy

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	"unitunnel/pkg/appstate"
)

var (
	wininet                 = syscall.NewLazyDLL("wininet.dll")
	procInternetSetOptionW  = wininet.NewProc("InternetSetOptionW")
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

const (
	INTERNET_OPTION_SETTINGS_CHANGED = 39
	INTERNET_OPTION_REFRESH          = 37
	HWND_BROADCAST                   = 0xFFFF
	WM_SETTINGCHANGE                 = 0x001A
	SMTO_ABORTIFHUNG                 = 0x0002
)

// EnableSystemProxy sets Windows system proxy to local HTTP (8081) and SOCKS5 (1080).
//
// Before touching the registry it persists the user's current proxy
// configuration, so DisableSystemProxy can restore it byte-for-byte instead of
// just switching the proxy off (which would silently destroy a corporate
// AutoConfigURL / proxy server).
func EnableSystemProxy(httpPort, socksPort int) error {
	if err := persistProxyStateIfMissing(); err != nil {
		return fmt.Errorf("no se pudo guardar el estado previo del proxy; no se modifica el sistema: %w", err)
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("error al abrir registro de Windows: %w", err)
	}
	defer k.Close()

	// Enable proxy: ProxyEnable = 1
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}

	// Set composite proxy server: HTTP, HTTPS and SOCKS
	var proxyVal string
	if httpPort > 0 && socksPort > 0 {
		proxyVal = fmt.Sprintf("http=127.0.0.1:%d;https=127.0.0.1:%d;socks=127.0.0.1:%d", httpPort, httpPort, socksPort)
	} else if httpPort > 0 {
		proxyVal = fmt.Sprintf("127.0.0.1:%d", httpPort)
	} else {
		proxyVal = fmt.Sprintf("socks=127.0.0.1:%d", socksPort)
	}

	if err := k.SetStringValue("ProxyServer", proxyVal); err != nil {
		return err
	}

	// Bypass local addresses and UCI intranet (*uci.cu, *.uci.cu)
	_ = k.SetStringValue("ProxyOverride", "*uci.cu;*.uci.cu;localhost;127.*;10.*;192.168.*;172.16.*;<local>")

	// A PAC decides per host: WhatsApp goes to the campus Squid (the browser
	// authenticates there itself — the only way its WebSocket works), while
	// everything else uses the local tunnel proxy.
	if httpPort > 0 {
		_ = k.SetStringValue("AutoConfigURL", fmt.Sprintf("http://127.0.0.1:%d/proxy.pac", httpPort))
	}

	// Refresh system settings
	refreshWinINet()

	// Enable UWP AppContainer Loopback Exemption for Microsoft Store
	EnableUWPStoreExemption()
	return nil
}

// EnableUWPStoreExemption exempts Microsoft Store and common Windows UWP apps from AppContainer loopback restrictions
func EnableUWPStoreExemption() {
	cmd := exec.Command("CheckNetIsolation.exe", "LoopbackExempt", "-a", "-n=Microsoft.WindowsStore_8wekyb3d8bbwe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	_ = cmd.Run()
}

// SetConsoleEnvironmentProxies sets HTTP_PROXY, ALL_PROXY and NO_PROXY in Windows User Environment
func SetConsoleEnvironmentProxies(httpPort, socksPort int) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	httpURL := fmt.Sprintf("http://127.0.0.1:%d", httpPort)
	socksURL := fmt.Sprintf("socks5://127.0.0.1:%d", socksPort)
	noProxy := "localhost,127.0.0.1,*.uci.cu,*uci.cu,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"

	_ = k.SetStringValue("HTTP_PROXY", httpURL)
	_ = k.SetStringValue("HTTPS_PROXY", httpURL)
	_ = k.SetStringValue("ALL_PROXY", socksURL)
	_ = k.SetStringValue("http_proxy", httpURL)
	_ = k.SetStringValue("https_proxy", httpURL)
	_ = k.SetStringValue("all_proxy", socksURL)
	_ = k.SetStringValue("NO_PROXY", noProxy)
	_ = k.SetStringValue("no_proxy", noProxy)
}

// RemoveConsoleEnvironmentProxies cleans up console proxy variables from User Environment
func RemoveConsoleEnvironmentProxies() {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE)
	if err != nil {
		return
	}

	_ = k.DeleteValue("HTTP_PROXY")
	_ = k.DeleteValue("HTTPS_PROXY")
	_ = k.DeleteValue("ALL_PROXY")
	_ = k.DeleteValue("http_proxy")
	_ = k.DeleteValue("https_proxy")
	_ = k.DeleteValue("all_proxy")
	_ = k.DeleteValue("NO_PROXY")
	_ = k.DeleteValue("no_proxy")
	k.Close()

	broadcastEnvironmentChange()
}

// cleanStaleLocalEnvProxies removes any leftover 127.0.0.1 proxy environment
// variables left in HKCU\Environment by older sessions without touching any
// user-defined corporate proxies.
func cleanStaleLocalEnvProxies() {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return
	}
	changed := false
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		if val, _, gErr := k.GetStringValue(name); gErr == nil && strings.Contains(val, "127.0.0.1:") {
			if dErr := k.DeleteValue(name); dErr == nil {
				changed = true
			}
		}
	}
	if changed {
		_ = k.DeleteValue("NO_PROXY")
		_ = k.DeleteValue("no_proxy")
	}
	k.Close()
	if changed {
		broadcastEnvironmentChange()
	}
}

// DisableSystemProxy restores the proxy configuration captured by
// EnableSystemProxy. When no snapshot exists (for example the app was never
// connected on this machine) it falls back to switching the proxy off.
func DisableSystemProxy() error {
	if state, err := loadProxyState(); err == nil && state != nil {
		if rerr := state.restore(); rerr != nil {
			return fmt.Errorf("no se pudo restaurar el proxy original: %w", rerr)
		}
		_ = appstate.Remove(proxyStateFile)
		cleanStaleLocalEnvProxies()
		flushDNSQuiet()
		return nil
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	_ = k.SetDWordValue("ProxyEnable", 0)
	refreshWinINet()

	// Clear any stale console environment variables
	RemoveConsoleEnvironmentProxies()
	flushDNSQuiet()
	return nil
}

func refreshWinINet() {
	_, _, _ = procInternetSetOptionW.Call(0, INTERNET_OPTION_SETTINGS_CHANGED, 0, 0)
	_, _, _ = procInternetSetOptionW.Call(0, INTERNET_OPTION_REFRESH, 0, 0)
}

func broadcastEnvironmentChange() {
	envPtr, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	_, _, _ = procSendMessageTimeoutW.Call(
		HWND_BROADCAST,
		WM_SETTINGCHANGE,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		SMTO_ABORTIFHUNG,
		2000,
		0,
	)
}

func flushDNSQuiet() {
	cmd := exec.Command("ipconfig", "/flushdns")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	_ = cmd.Run()
}
