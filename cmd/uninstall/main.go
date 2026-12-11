package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"rplus/win"
)

func main() {
	win.UTF8()
	fmt.Println("=== Удаление r+ ===")
	dir := win.LocalDir()

	if ok, _ := win.PathRemove(dir); ok {
		fmt.Println("[1/4] Папка удалена из PATH.")
	} else {
		fmt.Println("[1/4] В PATH записи не было.")
	}
	win.Broadcast()

	a := win.DelTree(`Software\Classes\.rp`)
	b := win.DelTree(`Software\Classes\RPlus.Script`)
	if a || b {
		fmt.Println("[2/4] Ассоциация .rp удалена.")
	} else {
		fmt.Println("[2/4] Ассоциация .rp не найдена.")
	}
	win.Notify()

	home, _ := os.UserHomeDir()
	for _, v := range []string{".vscode", ".vscode-insiders", ".vscode-oss"} {
		ents, _ := os.ReadDir(filepath.Join(home, v, "extensions"))
		for _, e := range ents {
			if strings.HasPrefix(strings.ToLower(e.Name()), "rplus.rplus-lang-") {
				os.RemoveAll(filepath.Join(home, v, "extensions", e.Name()))
			}
		}
	}
	fmt.Println("[3/4] Расширение VS Code удалено (настройка Code Runner в settings.json не тронута).")

	if _, err := os.Stat(dir); err != nil {
		fmt.Println("[4/4] Папка установки не найдена.")
		pause()
		return
	}
	self, _ := os.Executable()
	inside := win.Norm(filepath.Dir(self)) == win.Norm(dir)
	if !inside && os.RemoveAll(dir) == nil {
		fmt.Println("[4/4] Папка установки удалена.")
		pause()
		return
	}
	cmd := exec.Command("cmd.exe")
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000 | 0x00000200,
		CmdLine:       `cmd.exe /c "ping 127.0.0.1 -n 4 >nul & rmdir /s /q "` + dir + `""`,
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("[4/4] Не удалось запустить удаление папки:", err)
		pause()
		return
	}
	fmt.Println("[4/4] Папка будет удалена через несколько секунд.")
	fmt.Println("\nГотово. r+ удалён.")
	time.Sleep(time.Second)
}

func pause() {
	fmt.Println("\nГотово. r+ удалён.")
	fmt.Print("Нажмите Enter для выхода...")
	bufio.NewReader(os.Stdin).ReadString('\n')
}