package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

type Value interface{}
type List struct{ items []Value }
type Env = map[string]Value
type RErr struct{ msg string }

func syn(line int, m string) *RErr {
	return &RErr{fmt.Sprintf("Ошибка синтаксиса на строке %d: %s", line, m)}
}
func rte(line int, m string) *RErr {
	return &RErr{fmt.Sprintf("Ошибка выполнения на строке %d: %s", line, m)}
}

var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields("создай функцию измени покажи спроси если иначе пока повтори верни вызови истина ложь и или не равно больше меньше прочитай запиши добавь проверь подключи для") {
		reserved[w] = true
	}
}

var arity = map[string]int{"длина": 1, "тип": 1, "строка": 1, "число": 1, "целое": 1, "диапазон": 2}

// ---------------------------- Лексер ----------------------------
type Tok struct {
	K, S string
	V    Value
	L    int
}

func isDigit(r rune) bool  { return r >= '0' && r <= '9' }
func isLetter(r rune) bool { return unicode.IsLetter(r) || r == '_' }
func isWordCh(r rune) bool { return isLetter(r) || unicode.IsDigit(r) }

func lex(src string) []Tok {
	var toks []Tok
	stack := []int{0}
	n := 0
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	for idx, raw := range strings.Split(src, "\n") {
		n = idx + 1
		rs := []rune(raw)
		p := 0
		for p < len(rs) && (rs[p] == ' ' || rs[p] == '\t') {
			p++
		}
		if p == len(rs) || (p+1 < len(rs) && rs[p] == '/' && rs[p+1] == '/') {
			continue
		}
		for _, c := range rs[:p] {
			if c == '\t' {
				panic(syn(n, "Для отступов используйте 4 пробела, а не табуляцию."))
			}
		}
		top := stack[len(stack)-1]
		if p > top {
			if p-top != 4 {
				panic(syn(n, "Отступ должен быть ровно 4 пробела."))
			}
			stack = append(stack, p)
			toks = append(toks, Tok{K: "INDENT", L: n})
		} else {
			for p < stack[len(stack)-1] {
				stack = stack[:len(stack)-1]
				toks = append(toks, Tok{K: "DEDENT", L: n})
			}
			if p != stack[len(stack)-1] {
				panic(syn(n, "Неверный уровень отступа."))
			}
		}
		for p < len(rs) {
			c := rs[p]
			switch {
			case c == ' ' || c == '\t':
				p++
			case c == '/' && p+1 < len(rs) && rs[p+1] == '/':
				p = len(rs)
			case isDigit(c):
				q := p
				for q < len(rs) && isDigit(rs[q]) {
					q++
				}
				if q+1 < len(rs) && rs[q] == '.' && isDigit(rs[q+1]) {
					q++
					for q < len(rs) && isDigit(rs[q]) {
						q++
					}
					f, _ := strconv.ParseFloat(string(rs[p:q]), 64)
					toks = append(toks, Tok{K: "NUM", V: f, L: n})
				} else if v, err := strconv.ParseInt(string(rs[p:q]), 10, 64); err == nil {
					toks = append(toks, Tok{K: "NUM", V: v, L: n})
				} else {
					f, _ := strconv.ParseFloat(string(rs[p:q]), 64)
					toks = append(toks, Tok{K: "NUM", V: f, L: n})
				}
				p = q
			case c == '"':
				q := p + 1
				var sb strings.Builder
				closed := false
				for q < len(rs) {
					if rs[q] == '\\' && q+1 < len(rs) {
						switch rs[q+1] {
						case 'n':
							sb.WriteRune('\n')
						case 't':
							sb.WriteRune('\t')
						default:
							sb.WriteRune(rs[q+1])
						}
						q += 2
						continue
					}
					if rs[q] == '"' {
						closed = true
						q++
						break
					}
					sb.WriteRune(rs[q])
					q++
				}
				if !closed {
					panic(syn(n, "Строка не закрыта: пропущена закрывающая кавычка '\"'."))
				}
				toks = append(toks, Tok{K: "STR", S: sb.String(), V: sb.String(), L: n})
				p = q
			case isLetter(c):
				q := p
				for q < len(rs) && isWordCh(rs[q]) {
					q++
				}
				toks = append(toks, Tok{K: "WORD", S: string(rs[p:q]), L: n})
				p = q
			case strings.ContainsRune("+-*/%()[],:.", c):
				toks = append(toks, Tok{K: "OP", S: string(c), L: n})
				p++
			default:
				panic(syn(n, fmt.Sprintf("Неожиданный символ '%c'.", c)))
			}
		}
		toks = append(toks, Tok{K: "NL", L: n})
	}
	for len(stack) > 1 {
		stack = stack[:len(stack)-1]
		toks = append(toks, Tok{K: "DEDENT", L: n})
	}
	return append(toks, Tok{K: "EOF", L: n})
}

// ---------------------------- Парсер ----------------------------
type Node struct {
	K, S   string
	L      int
	V      Value
	A, B   *Node
	List   []*Node
	Body   []*Node
	Else   []*Node
	Params []string
}

type Parser struct {
	t []Tok
	i int
}

func parse(src string) []*Node { return (&Parser{t: lex(src)}).program() }

func (p *Parser) peek(o int) Tok {
	i := p.i + o
	if i >= len(p.t) {
		i = len(p.t) - 1
	}
	return p.t[i]
}
func (p *Parser) next() Tok { t := p.peek(0); p.i++; return t }
func (p *Parser) isWAt(w string, o int) bool {
	t := p.peek(o)
	return t.K == "WORD" && strings.ToLower(t.S) == w
}
func (p *Parser) isW(w string) bool { return p.isWAt(w, 0) }
func (p *Parser) isO(v string) bool { t := p.peek(0); return t.K == "OP" && t.S == v }
func (p *Parser) eatW(w, msg string) {
	if !p.isW(w) {
		if msg == "" {
			msg = fmt.Sprintf("Ожидалось слово '%s'.", w)
		}
		panic(syn(p.peek(0).L, msg))
	}
	p.next()
}
func (p *Parser) eatWs(msg string, ws ...string) {
	for _, w := range ws {
		p.eatW(w, msg)
	}
}
func (p *Parser) eatO(v, msg string) {
	if !p.isO(v) {
		if msg == "" {
			msg = fmt.Sprintf("Ожидался символ '%s'.", v)
		}
		panic(syn(p.peek(0).L, msg))
	}
	p.next()
}
func (p *Parser) name() string {
	t := p.peek(0)
	if t.K != "WORD" || reserved[strings.ToLower(t.S)] {
		panic(syn(t.L, "Ожидалось имя (не ключевое слово)."))
	}
	p.next()
	return t.S
}
func (p *Parser) end() {
	t := p.peek(0)
	if !p.isO(".") {
		panic(syn(t.L, "Ожидалась точка '.' в конце команды."))
	}
	p.next()
	if p.peek(0).K != "NL" {
		panic(syn(t.L, "После точки на строке не должно быть других команд."))
	}
	p.next()
}
func (p *Parser) program() []*Node {
	var out []*Node
	for p.peek(0).K != "EOF" {
		out = append(out, p.stmt())
	}
	return out
}
func (p *Parser) block(head string, line int) []*Node {
	if !p.isO(":") {
		panic(syn(p.peek(0).L, fmt.Sprintf("Ожидалось двоеточие ':' в конце заголовка '%s'.", head)))
	}
	p.next()
	if p.peek(0).K != "NL" {
		panic(syn(line, "После ':' команды должны идти на новой строке с отступом."))
	}
	p.next()
	if p.peek(0).K != "INDENT" {
		panic(syn(p.peek(0).L, fmt.Sprintf("Ожидался отступ (4 пробела) после '%s:'.", head)))
	}
	p.next()
	var body []*Node
	for k := p.peek(0).K; k != "DEDENT" && k != "EOF"; k = p.peek(0).K {
		body = append(body, p.stmt())
	}
	if p.peek(0).K == "DEDENT" {
		p.next()
	}
	return body
}

func (p *Parser) stmt() *Node {
	t := p.peek(0)
	line := t.L
	if t.K == "INDENT" {
		panic(syn(line, "Неожиданный отступ."))
	}
	if t.K != "WORD" {
		panic(syn(line, "Ожидалась команда (Создай, Измени, Покажи, Спроси, Если, Пока, Повтори, Верни, Вызови, Прочитай, Запиши, Добавь, Проверь, Подключи)."))
	}
	switch w := strings.ToLower(t.S); w {
	case "создай":
		p.next()
		if p.isW("функцию") {
			return p.funcDef(line)
		}
		nm := p.name()
		p.eatWs("Ожидалось: Создай <имя> и дай ему значение <выражение>.", "и", "дай", "ему", "значение")
		e := p.expr()
		p.end()
		return &Node{K: "let", L: line, S: nm, A: e}
	case "измени":
		p.next()
		nm := p.name()
		p.eatW("на", "Ожидалось: Измени <имя> на <выражение>.")
		e := p.expr()
		p.end()
		return &Node{K: "set", L: line, S: nm, A: e}
	case "покажи":
		p.next()
		var args []*Node
		if !p.isO(".") {
			args = append(args, p.expr())
			for p.isO(",") {
				p.next()
				args = append(args, p.expr())
			}
		}
		p.end()
		return &Node{K: "show", L: line, List: args}
	case "спроси":
		p.next()
		var nm string
		var e *Node
		if p.peek(0).K == "WORD" && p.isWAt("с", 1) {
			nm = p.name()
			p.next()
			p.eatW("текстом", "Ожидалось: Спроси <переменная> с текстом \"<подсказка>\".")
			e = p.expr()
		} else {
			e = p.add() // не expr(): слово 'и' - это и логическое И
			p.eatWs("Ожидалось: Спроси \"<подсказка>\" и сохрани ответ в <переменная>.", "и", "сохрани", "ответ", "в")
			nm = p.name()
		}
		p.end()
		return &Node{K: "ask", L: line, S: nm, A: e}
	case "прочитай":
		p.next()
		m := "Ожидалось: Прочитай файл \"путь\" в переменную <имя>."
		p.eatW("файл", m)
		path := p.expr()
		p.eatWs(m, "в", "переменную")
		nm := p.name()
		p.end()
		return &Node{K: "fread", L: line, A: path, S: nm}
	case "запиши", "добавь":
		p.next()
		m := "Ожидалось: Запиши в файл \"путь\" значение <выражение>."
		k := "fwrite"
		if w == "добавь" {
			m, k = "Ожидалось: Добавь в файл \"путь\" значение <выражение>.", "fappend"
		}
		p.eatWs(m, "в", "файл")
		path := p.expr()
		p.eatW("значение", m)
		e := p.expr()
		p.end()
		return &Node{K: k, L: line, A: path, B: e}
	case "проверь":
		p.next()
		m := "Ожидалось: Проверь существует ли файл \"путь\" в переменную <имя>."
		p.eatWs(m, "существует", "ли", "файл")
		path := p.expr()
		p.eatWs(m, "в", "переменную")
		nm := p.name()
		p.end()
		return &Node{K: "fexists", L: line, A: path, S: nm}
	case "подключи":
		p.next()
		e := p.expr()
		p.end()
		return &Node{K: "import", L: line, A: e}
	
	case "для":
		p.next()
		nm := p.name()
		p.eatW("в", "Ожидалось: Для <имя> в <список, строка или диапазон(x, y)>:")
		var e *Node
		if p.isW("диапазон") && p.peek(1).K == "OP" && p.peek(1).S == "(" {
			t := p.next()
			p.next()
			e = &Node{K: "call", L: t.L, S: "диапазон", List: p.exprList(")", "Ожидалась ')' после аргументов.")}
		} else {
			e = p.expr()
		}
		return &Node{K: "for", L: line, S: nm, A: e, Body: p.block("Для", line)}
	case "если":
		p.next()
		return p.ifStmt(line)
	case "пока":
		p.next()
		c := p.expr()
		return &Node{K: "while", L: line, A: c, Body: p.block("Пока", line)}
	case "повтори":
		p.next()
		e := p.expr()
		p.eatW("раз", "Ожидалось слово 'раз': Повтори <число> раз:")
		return &Node{K: "rep", L: line, A: e, Body: p.block("Повтори", line)}
	case "верни":
		p.next()
		var e *Node
		if !p.isO(".") {
			e = p.expr()
		}
		p.end()
		return &Node{K: "ret", L: line, A: e}
	case "вызови":
		e := p.expr()
		p.end()
		return &Node{K: "expr", L: line, A: e}
	case "иначе":
		panic(syn(line, "'Иначе' без предшествующего 'Если'."))
	}
	panic(syn(line, fmt.Sprintf("Неизвестная команда '%s'.", t.S)))
}

func (p *Parser) ifStmt(line int) *Node {
	c := p.expr()
	body := p.block("Если", line)
	var orelse []*Node
	if p.isW("иначе") {
		ln := p.next().L
		if p.isW("если") {
			p.next()
			orelse = []*Node{p.ifStmt(ln)}
		} else {
			orelse = p.block("Иначе", ln)
		}
	}
	return &Node{K: "if", L: line, A: c, Body: body, Else: orelse}
}

func (p *Parser) funcDef(line int) *Node {
	p.next() // 'функцию'
	nm := p.name()
	p.eatO("(", "Ожидалась '(' после имени функции.")
	var params []string
	if !p.isO(")") {
		params = append(params, p.name())
		for p.isO(",") {
			p.next()
			params = append(params, p.name())
		}
	}
	p.eatO(")", "Ожидалась ')' после параметров.")
	return &Node{K: "def", L: line, S: nm, Params: params, Body: p.block("Создай функцию", line)}
}

func (p *Parser) exprList(closer, msg string) []*Node {
	var out []*Node
	if !p.isO(closer) {
		out = append(out, p.expr())
		for p.isO(",") {
			p.next()
			out = append(out, p.expr())
		}
	}
	p.eatO(closer, msg)
	return out
}

func (p *Parser) expr() *Node {
	l := p.and()
	for p.isW("или") {
		ln := p.next().L
		l = &Node{K: "or", L: ln, A: l, B: p.and()}
	}
	return l
}
func (p *Parser) and() *Node {
	l := p.not()
	for p.isW("и") {
		ln := p.next().L
		l = &Node{K: "and", L: ln, A: l, B: p.not()}
	}
	return l
}
func (p *Parser) not() *Node {
	if p.isW("не") {
		ln := p.next().L
		return &Node{K: "not", L: ln, A: p.not()}
	}
	return p.cmp()
}
func (p *Parser) cmp() *Node {
	l := p.add()
	for p.peek(0).K == "WORD" {
		t := p.peek(0)
		w := strings.ToLower(t.S)
		var op string
		switch {
		case w == "равно":
			p.next()
			op = "=="
		case w == "не" && p.isWAt("равно", 1):
			p.next()
			p.next()
			op = "!="
		case w == "больше" || w == "меньше":
			p.next()
			op = ">"
			if w == "меньше" {
				op = "<"
			}
			if p.isW("или") && p.isWAt("равно", 1) {
				p.next()
				p.next()
				op += "="
			}
		default:
			return l
		}
		l = &Node{K: "cmp", L: t.L, S: op, A: l, B: p.add()}
	}
	return l
}
func (p *Parser) add() *Node {
	l := p.mul()
	for p.isO("+") || p.isO("-") {
		t := p.next()
		l = &Node{K: "bin", L: t.L, S: t.S, A: l, B: p.mul()}
	}
	return l
}
func (p *Parser) mul() *Node {
	l := p.unary()
	for p.isO("*") || p.isO("/") || p.isO("%") {
		t := p.next()
		l = &Node{K: "bin", L: t.L, S: t.S, A: l, B: p.unary()}
	}
	return l
}
func (p *Parser) unary() *Node {
	if p.isO("-") {
		ln := p.next().L
		return &Node{K: "neg", L: ln, A: p.unary()}
	}
	return p.postfix()
}
func (p *Parser) postfix() *Node {
	e := p.primary()
	for p.isO("[") {
		ln := p.next().L
		i := p.expr()
		p.eatO("]", "Ожидалась закрывающая ']'.")
		e = &Node{K: "idx", L: ln, A: e, B: i}
	}
	return e
}
func (p *Parser) primary() *Node {
	t := p.peek(0)
	switch t.K {
	case "NUM", "STR":
		p.next()
		return &Node{K: "lit", L: t.L, V: t.V}
	case "WORD":
		w := strings.ToLower(t.S)
		if w == "истина" || w == "ложь" {
			p.next()
			return &Node{K: "lit", L: t.L, V: w == "истина"}
		}
		if w == "вызови" {
			p.next()
			nm := p.name()
			p.eatO("(", "Ожидалась '(' после имени функции в вызове.")
			return &Node{K: "call", L: t.L, S: nm, List: p.exprList(")", "Ожидалась ')' после аргументов.")}
		}
		if reserved[w] {
			panic(syn(t.L, fmt.Sprintf("Ожидалось выражение, но найдено слово '%s'.", t.S)))
		}
		p.next()
		return &Node{K: "var", L: t.L, S: t.S}
	case "OP":
		if t.S == "(" {
			p.next()
			e := p.expr()
			p.eatO(")", "Ожидалась закрывающая ')'.")
			return e
		}
		if t.S == "[" {
			p.next()
			return &Node{K: "list", L: t.L, List: p.exprList("]", "Ожидалась закрывающая ']' в списке.")}
		}
	}
	panic(syn(t.L, "Ожидалось выражение."))
}

// ------------------------- Значения -------------------------
func tname(v Value) string {
	switch v.(type) {
	case nil:
		return "ничего"
	case bool:
		return "логическое"
	case int64, float64:
		return "число"
	case string:
		return "строка"
	case *List:
		return "список"
	}
	return "ничего"
}

func fmtv(v Value, top bool) string {
	switch x := v.(type) {
	case nil:
		return "ничего"
	case bool:
		if x {
			return "истина"
		}
		return "ложь"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		if top {
			return x
		}
		return `"` + x + `"`
	case *List:
		parts := make([]string, len(x.items))
		for i, it := range x.items {
			parts[i] = fmtv(it, false)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return fmt.Sprint(v)
}

func isNum(v Value) bool {
	switch v.(type) {
	case int64, float64:
		return true
	}
	return false
}
func toF(v Value) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}
func toIntVal(v Value) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 9e18 {
			return int64(x), true
		}
	}
	return 0, false
}
func truthy(v Value) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case *List:
		return len(x.items) > 0
	}
	return true
}
func equal(a, b Value) bool {
	if isNum(a) && isNum(b) {
		if x, ok := a.(int64); ok {
			if y, ok := b.(int64); ok {
				return x == y
			}
		}
		return toF(a) == toF(b)
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case *List:
		y, ok := b.(*List)
		if !ok || len(x.items) != len(y.items) {
			return false
		}
		for i := range x.items {
			if !equal(x.items[i], y.items[i]) {
				return false
			}
		}
		return true
	}
	return false
}
func compare(a, b Value) (int, bool) {
	if x, ok := a.(int64); ok {
		if y, ok := b.(int64); ok {
			switch {
			case x < y:
				return -1, true
			case x > y:
				return 1, true
			}
			return 0, true
		}
	}
	if isNum(a) && isNum(b) {
		x, y := toF(a), toF(b)
		switch {
		case x < y:
			return -1, true
		case x > y:
			return 1, true
		}
		return 0, true
	}
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			return strings.Compare(x, y), true
		}
	}
	return 0, false
}

// ------------------------- Интерпретатор -------------------------
type Func struct {
	params []string
	body   []*Node
	dir    string
}

type Interp struct {
	g       Env
	funcs   map[string]*Func
	depth   int
	dirs    []string
	loading []string
	loaded  map[string]bool
}

var stdin = bufio.NewReader(os.Stdin)
var bom = []byte{0xEF, 0xBB, 0xBF}
var numInRe = regexp.MustCompile(`^\s*-?\d+(\.\d+)?\s*$`)
var intRe = regexp.MustCompile(`^-?\d+$`)
var fltRe = regexp.MustCompile(`^-?\d+\.\d+$`)

func key(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func newInterp(path string) *Interp {
	s := &Interp{g: Env{}, funcs: map[string]*Func{}, loaded: map[string]bool{}}
	if path != "" {
		full, _ := filepath.Abs(path)
		if r, err := filepath.EvalSymlinks(full); err == nil {
			full = r
		}
		s.dirs = []string{filepath.Dir(full)}
		s.loading = []string{key(full)}
	} else {
		wd, _ := os.Getwd()
		s.dirs = []string{wd}
	}
	return s
}

func (s *Interp) look(nm string, env Env, line int) Value {
	if v, ok := env[nm]; ok {
		return v
	}
	if v, ok := s.g[nm]; ok {
		return v
	}
	panic(rte(line, fmt.Sprintf("Переменная '%s' не определена.", nm)))
}

func (s *Interp) assign(nm string, v Value, env Env) {
	_, inEnv := env[nm]
	_, inG := s.g[nm]
	if inEnv || !inG {
		env[nm] = v
	} else {
		s.g[nm] = v
	}
}

// --- файлы ---
func ferr(err error, path string, line int, read bool) *RErr {
	var m string
	if fi, e := os.Stat(path); e == nil && fi.IsDir() {
		m = fmt.Sprintf("'%s' - это папка, а не файл.", path)
	} else if errors.Is(err, fs.ErrNotExist) {
		if read {
			m = fmt.Sprintf("Файл '%s' не найден.", path)
		} else {
			m = fmt.Sprintf("Папка для файла '%s' не существует.", path)
		}
	} else if errors.Is(err, fs.ErrPermission) {
		m = fmt.Sprintf("Нет доступа к файлу '%s' (недостаточно прав).", path)
	} else {
		m = fmt.Sprintf("Ошибка при работе с файлом '%s': %v", path, err)
	}
	return rte(line, m)
}

func fpath(v Value, line int) string {
	p, ok := v.(string)
	if !ok || p == "" {
		panic(rte(line, "Путь к файлу должен быть непустой строкой."))
	}
	return p
}

func (s *Interp) readFile(path string, line int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(ferr(err, path, line, true))
	}
	b = bytes.TrimPrefix(b, bom)
	if !utf8.Valid(b) {
		panic(rte(line, fmt.Sprintf("Файл '%s' не является текстом в кодировке UTF-8.", path)))
	}
	return string(b)
}

func (s *Interp) writeFile(path, text string, appendMode bool, line int) {
	flag := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if appendMode {
		flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	}
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		panic(ferr(err, path, line, false))
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		panic(ferr(err, path, line, false))
	}
}

// --- модули ---
func (s *Interp) doImport(spec Value, line int) {
	sp, ok := spec.(string)
	if !ok || strings.TrimSpace(sp) == "" {
		panic(rte(line, "Имя модуля должно быть непустой строкой."))
	}
	p := sp
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.dirs[len(s.dirs)-1], sp)
	}
	cands := []string{p}
	if !strings.HasSuffix(strings.ToLower(p), ".rp") {
		cands = append(cands, p+".rp")
	}
	found := ""
	for _, c := range cands {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			found = c
			break
		}
	}
	if found == "" {
		panic(rte(line, fmt.Sprintf("Модуль '%s' не найден (искали: %s).", sp, p)))
	}
	full := found
	if r, err := filepath.EvalSymlinks(found); err == nil {
		full = r
	}
	if a, err := filepath.Abs(full); err == nil {
		full = a
	}
	k := key(full)
	for _, l := range s.loading {
		if l == k {
			panic(rte(line, fmt.Sprintf("Циклический импорт модуля '%s'.", sp)))
		}
	}
	if s.loaded[k] {
		return
	}
	src := s.readFile(full, line)
	s.loading = append(s.loading, k)
	s.dirs = append(s.dirs, filepath.Dir(full))
	defer func() {
		s.loading = s.loading[:len(s.loading)-1]
		s.dirs = s.dirs[:len(s.dirs)-1]
	}()
	func() {
		defer func() {
			if r := recover(); r != nil {
				if e, ok := r.(*RErr); ok {
					panic(rte(line, fmt.Sprintf("Ошибка в модуле '%s': %s", sp, e.msg)))
				}
				panic(r)
			}
		}()
		s.execBlock(parse(src), s.g, false)
	}()
	s.loaded[k] = true
}

// --- выполнение ---
func (s *Interp) execBlock(stmts []*Node, env Env, fn bool) (bool, Value) {
	for _, st := range stmts {
		if r, v := s.exec(st, env, fn); r {
			return true, v
		}
	}
	return false, nil
}

func (s *Interp) exec(st *Node, env Env, fn bool) (bool, Value) {
	line := st.L
	switch st.K {
	case "let":
		env[st.S] = s.ev(st.A, env)
	case "set":
		v := s.ev(st.A, env)
		if _, ok := env[st.S]; ok {
			env[st.S] = v
		} else if _, ok := s.g[st.S]; ok {
			s.g[st.S] = v
		} else {
			panic(rte(line, fmt.Sprintf("Переменная '%s' не определена. Сначала создайте её командой 'Создай'.", st.S)))
		}
	case "show":
		parts := make([]string, len(st.List))
		for i, a := range st.List {
			parts[i] = fmtv(s.ev(a, env), true)
		}
		fmt.Println(strings.Join(parts, " "))
	case "ask":
		fmt.Print(fmtv(s.ev(st.A, env), true))
		t, _ := stdin.ReadString('\n')
		t = strings.TrimRight(t, "\r\n")
		var v Value = t
		if numInRe.MatchString(t) {
			tt := strings.TrimSpace(t)
			if strings.Contains(tt, ".") {
				if f, err := strconv.ParseFloat(tt, 64); err == nil {
					v = f
				}
			} else if n, err := strconv.ParseInt(tt, 10, 64); err == nil {
				v = n
			}
		}
		s.assign(st.S, v, env)
	case "fread":
		path := fpath(s.ev(st.A, env), line)
		s.assign(st.S, s.readFile(path, line), env)
	case "fwrite", "fappend":
		path := fpath(s.ev(st.A, env), line)
		s.writeFile(path, fmtv(s.ev(st.B, env), true), st.K == "fappend", line)
	case "fexists":
		path := fpath(s.ev(st.A, env), line)
		fi, err := os.Stat(path)
		s.assign(st.S, err == nil && !fi.IsDir(), env)
	case "import":
		s.doImport(s.ev(st.A, env), line)
	case "if":
		body := st.Else
		if truthy(s.ev(st.A, env)) {
			body = st.Body
		}
		return s.execBlock(body, env, fn)
	case "while":
		for truthy(s.ev(st.A, env)) {
			if r, v := s.execBlock(st.Body, env, fn); r {
				return true, v
			}
		}
	case "for":
		var items []Value
		switch x := s.ev(st.A, env).(type) {
		case *List:
			items = append([]Value(nil), x.items...)
		case string:
			for _, r := range x {
				items = append(items, string(r))
			}
		default:
			panic(rte(line, "После 'в' должен стоять список, строка или диапазон(x, y)."))
		}
		for _, it := range items {
			s.assign(st.S, it, env)
			if r, v := s.execBlock(st.Body, env, fn); r {
				return true, v
			}
		}
	case "rep":
		n, ok := toIntVal(s.ev(st.A, env))
		if !ok || n < 0 {
			panic(rte(line, "После 'Повтори' должно стоять неотрицательное целое число."))
		}
		for i := int64(0); i < n; i++ {
			if r, v := s.execBlock(st.Body, env, fn); r {
				return true, v
			}
		}
	case "def":
		s.funcs[st.S] = &Func{st.Params, st.Body, s.dirs[len(s.dirs)-1]}
	case "ret":
		if !fn {
			panic(rte(line, "'Верни' можно использовать только внутри функции."))
		}
		var v Value
		if st.A != nil {
			v = s.ev(st.A, env)
		}
		return true, v
	case "expr":
		s.ev(st.A, env)
	}
	return false, nil
}

func (s *Interp) ev(n *Node, env Env) Value {
	switch n.K {
	case "lit":
		return n.V
	case "var":
		return s.look(n.S, env, n.L)
	case "list":
		items := make([]Value, 0, len(n.List))
		for _, e := range n.List {
			items = append(items, s.ev(e, env))
		}
		return &List{items}
	case "neg":
		switch x := s.ev(n.A, env).(type) {
		case int64:
			return -x
		case float64:
			return -x
		default:
			panic(rte(n.L, fmt.Sprintf("Нельзя взять отрицание значения типа '%s'.", tname(x))))
		}
	case "not":
		return !truthy(s.ev(n.A, env))
	case "and":
		return truthy(s.ev(n.A, env)) && truthy(s.ev(n.B, env))
	case "or":
		return truthy(s.ev(n.A, env)) || truthy(s.ev(n.B, env))
	case "bin":
		a := s.ev(n.A, env)
		return s.binop(n.S, a, s.ev(n.B, env), n.L)
	case "cmp":
		a := s.ev(n.A, env)
		b := s.ev(n.B, env)
		switch n.S {
		case "==":
			return equal(a, b)
		case "!=":
			return !equal(a, b)
		}
		c, ok := compare(a, b)
		if !ok {
			panic(rte(n.L, fmt.Sprintf("Нельзя сравнить значения типов '%s' и '%s'.", tname(a), tname(b))))
		}
		switch n.S {
		case ">":
			return c > 0
		case "<":
			return c < 0
		case ">=":
			return c >= 0
		}
		return c <= 0
	case "idx":
		a := s.ev(n.A, env)
		iv := s.ev(n.B, env)
		size := 0
		switch x := a.(type) {
		case *List:
			size = len(x.items)
		case string:
			size = utf8.RuneCountInString(x)
		default:
			panic(rte(n.L, fmt.Sprintf("Индексация невозможна для типа '%s'.", tname(a))))
		}
		i, ok := toIntVal(iv)
		if !ok {
			panic(rte(n.L, "Индекс должен быть целым числом."))
		}
		if i < 0 {
			i += int64(size)
		}
		if i < 0 || i >= int64(size) {
			panic(rte(n.L, "Индекс выходит за границы (нумерация с 0)."))
		}
		if l, ok := a.(*List); ok {
			return l.items[i]
		}
		return string([]rune(a.(string))[i])
	case "call":
		args := make([]Value, len(n.List))
		for i, e := range n.List {
			args[i] = s.ev(e, env)
		}
		return s.call(n.S, args, n.L)
	}
	panic(rte(n.L, "Неизвестный узел выражения."))
}

func repeat(v Value, n int64) Value {
	if n < 0 {
		n = 0
	}
	if str, ok := v.(string); ok {
		return strings.Repeat(str, int(n))
	}
	l := v.(*List)
	out := make([]Value, 0, len(l.items)*int(n))
	for i := int64(0); i < n; i++ {
		out = append(out, l.items...)
	}
	return &List{out}
}

func (s *Interp) binop(op string, a, b Value, line int) Value {
	bad := func() *RErr {
		return rte(line, fmt.Sprintf("Нельзя применить '%s' к значениям типов '%s' и '%s'.", op, tname(a), tname(b)))
	}
	ai, aInt := a.(int64)
	bi, bInt := b.(int64)
	switch op {
	case "+":
		if aInt && bInt {
			return ai + bi
		}
		if isNum(a) && isNum(b) {
			return toF(a) + toF(b)
		}
		if x, ok := a.(string); ok {
			if y, ok := b.(string); ok {
				return x + y
			}
		}
		if x, ok := a.(*List); ok {
			if y, ok := b.(*List); ok {
				out := make([]Value, 0, len(x.items)+len(y.items))
				return &List{append(append(out, x.items...), y.items...)}
			}
		}
	case "-":
		if aInt && bInt {
			return ai - bi
		}
		if isNum(a) && isNum(b) {
			return toF(a) - toF(b)
		}
	case "*":
		if aInt && bInt {
			return ai * bi
		}
		if isNum(a) && isNum(b) {
			return toF(a) * toF(b)
		}
		_, aS := a.(string)
		_, aL := a.(*List)
		_, bS := b.(string)
		_, bL := b.(*List)
		if (aS || aL) && bInt {
			return repeat(a, bi)
		}
		if (bS || bL) && aInt {
			return repeat(b, ai)
		}
	case "/", "%":
		if !isNum(a) || !isNum(b) {
			break
		}
		if toF(b) == 0 {
			panic(rte(line, "Деление на ноль."))
		}
		if op == "%" {
			if aInt && bInt {
				r := ai % bi
				if r != 0 && (r < 0) != (bi < 0) {
					r += bi
				}
				return r
			}
			y := toF(b)
			r := math.Mod(toF(a), y)
			if r != 0 && (r < 0) != (y < 0) {
				r += y
			}
			return r
		}
		r := toF(a) / toF(b)
		if r == math.Trunc(r) && math.Abs(r) < 9e18 {
			return int64(r)
		}
		return r
	}
	panic(bad())
}

// --- встроенные функции ---
func (s *Interp) toNum(v Value, line int) Value {
	switch x := v.(type) {
	case int64, float64:
		return v
	case string:
		t := strings.TrimSpace(x)
		if intRe.MatchString(t) {
			if n, err := strconv.ParseInt(t, 10, 64); err == nil {
				return n
			}
		} else if fltRe.MatchString(t) {
			if f, err := strconv.ParseFloat(t, 64); err == nil {
				return f
			}
		}
		panic(rte(line, fmt.Sprintf("Нельзя преобразовать строку \"%s\" в число.", x)))
	}
	panic(rte(line, fmt.Sprintf("Нельзя преобразовать значение типа '%s' в число.", tname(v))))
}

func (s *Interp) builtin(nm string, a []Value, line int) Value {
	v := a[0]
	switch nm {
	case "длина":
		switch x := v.(type) {
		case string:
			return int64(utf8.RuneCountInString(x))
		case *List:
			return int64(len(x.items))
		}
		panic(rte(line, "'длина' принимает один аргумент: строку или список."))
	case "тип":
		return tname(v)
	case "строка":
		return fmtv(v, true)
	case "число":
		return s.toNum(v, line)
	case "целое":
		n := s.toNum(v, line)
		if f, ok := n.(float64); ok {
			if math.IsNaN(f) || math.Abs(f) > 9e18 {
				panic(rte(line, "Значение невозможно преобразовать в целое число."))
			}
			return int64(f)
		}
		return n
	}
	lo, ok1 := toIntVal(a[0])
	hi, ok2 := toIntVal(a[1])
	if !ok1 || !ok2 {
		panic(rte(line, "'диапазон' принимает целые числа."))
	}
	if hi-lo > 10000000 {
		panic(rte(line, "Диапазон слишком большой (максимум 10 000 000 элементов)."))
	}
	var items []Value
	for i := lo; i < hi; i++ {
		items = append(items, i)
	}
	return &List{items}
}

func (s *Interp) call(nm string, args []Value, line int) Value {
	if f, ok := s.funcs[nm]; ok {
		if len(args) != len(f.params) {
			panic(rte(line, fmt.Sprintf("Функция '%s' ожидает аргументов: %d, получено: %d.", nm, len(f.params), len(args))))
		}
		if s.depth > 400 {
			panic(rte(line, "Слишком глубокая рекурсия."))
		}
		s.depth++
		s.dirs = append(s.dirs, f.dir)
		defer func() { s.depth--; s.dirs = s.dirs[:len(s.dirs)-1] }()
		env := Env{}
		for i, pn := range f.params {
			env[pn] = args[i]
		}
		if r, v := s.execBlock(f.body, env, true); r {
			return v
		}
		return nil
	}
	if ar, ok := arity[nm]; ok {
		if len(args) != ar {
			panic(rte(line, fmt.Sprintf("Функция '%s' ожидает аргументов: %d, получено: %d.", nm, ar, len(args))))
		}
		return s.builtin(nm, args, line)
	}
	panic(rte(line, fmt.Sprintf("Функция '%s' не определена.", nm)))
}

// ---------------------------- Запуск ----------------------------
func setupConsole() func() {
	k := syscall.NewLazyDLL("kernel32.dll")
	getO, getI := k.NewProc("GetConsoleOutputCP"), k.NewProc("GetConsoleCP")
	setO, setI := k.NewProc("SetConsoleOutputCP"), k.NewProc("SetConsoleCP")
	o, _, _ := getO.Call()
	i, _, _ := getI.Call()
	setO.Call(65001)
	setI.Call(65001)
	return func() {
		if o != 0 {
			setO.Call(o)
		}
		if i != 0 {
			setI.Call(i)
		}
	}
}

func run() (code int) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(*RErr); ok {
				fmt.Fprintln(os.Stderr, e.msg)
			} else {
				fmt.Fprintf(os.Stderr, "Внутренняя ошибка интерпретатора: %v\n", r)
			}
			code = 1
		}
	}()
	if len(os.Args) != 2 {
		fmt.Println("Использование: r+ программа.rp")
		return 1
	}
	path := os.Args[1]
	if !strings.HasSuffix(strings.ToLower(path), ".rp") {
		fmt.Println("Ошибка: файл программы должен иметь расширение .rp")
		return 1
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("Ошибка: файл '%s' не найден или недоступен.\n", path)
		return 1
	}
	data = bytes.TrimPrefix(data, bom)
	if !utf8.Valid(data) {
		fmt.Fprintf(os.Stderr, "Ошибка: '%s' не является текстом в кодировке UTF-8.\n", path)
		return 1
	}
	in := newInterp(path)
	in.execBlock(parse(string(data)), in.g, false)
	return 0
}

func main() {
	restore := setupConsole()
	code := run()
	restore()
	os.Exit(code)
}