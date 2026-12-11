package win

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

func UTF8() func() {
	k := syscall.NewLazyDLL("kernel32.dll")
	getO := k.NewProc("GetConsoleOutputCP")
	setO, setI := k.NewProc("SetConsoleOutputCP"), k.NewProc("SetConsoleCP")
	o, _, _ := getO.Call()
	setO.Call(65001)
	setI.Call(65001)
	return func() {
		if o != 0 {
			setO.Call(o)
		}
	}
}

func Broadcast() {
	p, _ := syscall.UTF16PtrFromString("Environment")
	var res uintptr
	syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		0xFFFF, 0x001A, 0, uintptr(unsafe.Pointer(p)), 2, 5000, uintptr(unsafe.Pointer(&res)))
}

func Notify() {
	syscall.NewLazyDLL("shell32.dll").NewProc("SHChangeNotify").Call(0x08000000, 0, 0, 0)
}

func Norm(p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if e, err := registry.ExpandString(p); err == nil {
		p = e
	}
	return strings.ToLower(filepath.Clean(p))
}

func splitPath(cur string) []string {
	var out []string
	for _, p := range strings.Split(cur, ";") {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

func openEnv() (registry.Key, error) {
	return registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
}

// PathAdd добавляет token (например %LOCALAPPDATA%\rplus) в пользовательский PATH.
func PathAdd(dir, token string) (bool, error) {
	k, err := openEnv()
	if err != nil {
		return false, err
	}
	defer k.Close()
	cur, _, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return false, err
	}
	parts := splitPath(cur)
	for _, p := range parts {
		if Norm(p) == Norm(dir) {
			return false, nil
		}
	}
	return true, k.SetExpandStringValue("Path", strings.Join(append(parts, token), ";"))
}

func PathRemove(dir string) (bool, error) {
	k, err := openEnv()
	if err != nil {
		return false, nil
	}
	defer k.Close()
	cur, _, err := k.GetStringValue("Path")
	if err != nil {
		return false, nil
	}
	parts := splitPath(cur)
	var keep []string
	for _, p := range parts {
		if Norm(p) != Norm(dir) {
			keep = append(keep, p)
		}
	}
	if len(keep) == len(parts) {
		return false, nil
	}
	if len(keep) == 0 {
		return true, k.DeleteValue("Path")
	}
	return true, k.SetExpandStringValue("Path", strings.Join(keep, ";"))
}

func Put(sub, name, val string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\`+sub, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, val)
}

func DelTree(path string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, s := range subs {
		DelTree(path + `\` + s)
	}
	return registry.DeleteKey(registry.CURRENT_USER, path) == nil
}

func LocalDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, "AppData", "Local")
	}
	return filepath.Join(base, "rplus")
}