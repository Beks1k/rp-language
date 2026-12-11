package main

import (
	"bufio"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"rplus/win"
)

//go:embed payload vscode
var assets embed.FS

const extName = "rplus.rplus-lang-0.0.1"

var variants = [][2]string{{".vscode", "Code"}, {".vscode-insiders", "Code - Insiders"}, {".vscode-oss", "VSCodium"}}

func put(dir, name, payload string, mode os.FileMode) error {
	b, err := assets.ReadFile("payload/" + payload)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), b, mode)
}

// ---------- Code Runner ----------
const crKey = `"code-runner.executorMapByFileExtension"`
const skip = `(?:\s|//[^\n]*(?:\n|$)|/\*.*?\*/)*`

var (
	skipRe = regexp.MustCompile(`(?s)^` + skip)
	openRe = regexp.MustCompile(`(?s)^` + skip + `\{`)
	keyRe  = regexp.MustCompile(`"code-runner\.executorMapByFileExtension"\s*:\s*\{`)
	rpRe   = regexp.MustCompile(`"\.rp"\s*:`)
)

func comma(text string, pos int) string {
	rest := text[pos:]
	m := skipRe.FindString(rest)
	if strings.HasPrefix(rest[len(m):], "}") {
		return ""
	}
	return ","
}

func patchSettings(path string) string {
	fresh := "{\n    " + crKey + ": {\n        \".rp\": \"r+\"\n    }\n}\n"
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return "ошибка: " + err.Error()
		}
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(fresh), 0o644); err != nil {
			return "ошибка: " + err.Error()
		}
		return "settings.json создан"
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	var nt string
	if strings.TrimSpace(text) == "" {
		nt = fresh
	} else if loc := keyRe.FindStringIndex(text); loc != nil {
		end := loc[1]
		seg := text[end:]
		if i := strings.Index(seg, "}"); i >= 0 {
			seg = seg[:i]
		}
		if rpRe.MatchString(seg) {
			return "'.rp' уже настроен"
		}
		nt = text[:end] + "\n        \".rp\": \"r+\"" + comma(text, end) + text[end:]
	} else {
		loc := openRe.FindStringIndex(text)
		if loc == nil {
			return "не удалось разобрать settings.json - пропущено"
		}
		end := loc[1]
		nt = text[:end] + "\n    " + crKey + ": {\n        \".rp\": \"r+\"\n    }" + comma(text, end) + text[end:]
	}
	if _, err := os.Stat(path + ".rplus.bak"); err != nil {
		os.WriteFile(path+".rplus.bak", b, 0o644)
	}
	if err := os.WriteFile(path, []byte(nt), 0o644); err != nil {
		return "ошибка: " + err.Error()
	}
	return "добавлено"
}

func installVSCode() {
	home, _ := os.UserHomeDir()
	appdata := os.Getenv("APPDATA")
	if appdata == "" {
		appdata = filepath.Join(home, "AppData", "Roaming")
	}
	found := false
	for _, v := range variants {
		ext := filepath.Join(home, v[0], "extensions")
		ents, err := os.ReadDir(ext)
		if err != nil {
			continue
		}
		found = true
		hasCR := false
		for _, e := range ents {
			n := strings.ToLower(e.Name())
			if strings.HasPrefix(n, "rplus.rplus-lang-") {
				os.RemoveAll(filepath.Join(ext, e.Name()))
			}
			if strings.HasPrefix(n, "formulahendry.code-runner-") {
				hasCR = true
			}
		}
		err = fs.WalkDir(assets, "vscode", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := assets.ReadFile(p)
			if err != nil {
				return err
			}
			dst := filepath.Join(ext, extName, filepath.FromSlash(strings.TrimPrefix(p, "vscode/")))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			return os.WriteFile(dst, data, 0o644)
		})
		if err != nil {
			fmt.Printf("[!] %s: ошибка - %v\n", v[1], err)
			continue
		}
		fmt.Printf("[+] %s: расширение r+ (иконка и подсветка .rp) установлено.\n", v[1])
		if hasCR {
			fmt.Printf("[+] %s: Code Runner - %s.\n", v[1], patchSettings(filepath.Join(appdata, v[1], "User", "settings.json")))
		}
	}
	if !found {
		fmt.Println("[+] VS Code не найден - шаг пропущен.")
	}
}

func finish(code int) {
	fmt.Print("\nНажмите Enter для выхода...")
	bufio.NewReader(os.Stdin).ReadString('\n')
	os.Exit(code)
}

func fatal(err error) {
	fmt.Printf("ОШИБКА: %v\nЗакройте запущенные программы r+ и повторите установку.\n", err)
	finish(1)
}

func main() {
	win.UTF8()
	fmt.Println("=== Установка r+ ===")
	dir := win.LocalDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fatal(err)
	}
	fmt.Println("[1/5] Папка установки:", dir)

	exe := filepath.Join(dir, "r+.exe")
	ico := filepath.Join(dir, "rplus.ico")
	for _, f := range [][3]string{{dir, "r+.exe", "rplus_bin.exe"}, {dir, "Uninstall.exe", "uninstall_bin.exe"}, {dir, "rplus.ico", "rplus.ico"}} {
		if err := put(f[0], f[1], f[2], 0o755); err != nil {
			fatal(err)
		}
	}
	fmt.Println("[2/5] r+.exe, Uninstall.exe и иконка установлены.")

	changed, err := win.PathAdd(dir, `%LOCALAPPDATA%\rplus`)
	if err != nil {
		fatal(err)
	}
	win.Broadcast()
	if changed {
		fmt.Println("[3/5] Папка добавлена в PATH.")
	} else {
		fmt.Println("[3/5] Папка уже есть в PATH.")
	}

	reg := [][3]string{
		{".rp", "", "RPlus.Script"},
		{`.rp\ShellNew`, "NullFile", ""},
		{"RPlus.Script", "", "Файл r+ (.rp)"},
		{`RPlus.Script\DefaultIcon`, "", `"` + ico + `",0`},
		{`RPlus.Script\shell`, "", "open"},
		{`RPlus.Script\shell\open\command`, "", `cmd.exe /k ""` + exe + `" "%1""`},
	}
	for _, r := range reg {
		if err := win.Put(r[0], r[1], r[2]); err != nil {
			fatal(err)
		}
	}
	win.Notify()
	fmt.Println("[4/5] Файлы .rp зарегистрированы (иконка, двойной щелчок, меню 'Создать').")

	fmt.Println("[5/5] VS Code:")
	installVSCode()

	fmt.Println("\nГотово! Откройте НОВОЕ окно CMD/PowerShell и выполните:  r+ имя_файла.rp")
	finish(0)
}