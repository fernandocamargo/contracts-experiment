package driver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Finding struct {
	Check   string  `json:"check"`
	Folder  string  `json:"folder"`
	File    *string `json:"file"`
	Line    *int    `json:"line"`
	Code    *string `json:"code"`
	Message string  `json:"message"`
	Owner   string  `json:"owner"`
}

func command(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	// Go tools spawn children; the shared deadline must stop those children too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	return cmd.CombinedOutput()
}

const bPath = "checkout/arms/b"

func Generate(ctx context.Context, root string) ([]byte, error) {
	return command(ctx, filepath.Join(root, bPath), "go", "generate", "./features")
}

func Manifest(ctx context.Context, root string, paths []string) ([]Folder, error) {
	args := []string{"go", "run", "./cmd/generate", "-slots"}
	for _, path := range paths {
		path = filepath.ToSlash(filepath.Clean(path))
		if !strings.HasPrefix(path, bPath+"/features/") || strings.Contains(path, "#") {
			return nil, fmt.Errorf("folder outside features: %s", path)
		}
		args = append(args, strings.TrimPrefix(path, bPath+"/"))
	}
	raw, err := command(ctx, filepath.Join(root, bPath), args...)
	if err != nil {
		return nil, fmt.Errorf("manifest: %w: %s", err, raw)
	}
	var folders []Folder
	if err := json.Unmarshal(raw, &folders); err != nil {
		return nil, err
	}
	for i := range folders {
		folders[i].Folder = bPath + "/" + folders[i].Folder
	}
	return folders, nil
}

func folderAt(root, path string, folders []Folder) Folder {
	if filepath.IsAbs(path) {
		path, _ = filepath.Rel(root, path)
	}
	path = filepath.ToSlash(path)
	for _, folder := range folders {
		if strings.HasPrefix(path, folder.Folder+"/") || path == folder.Folder || strings.HasSuffix(path, "/features/"+filepath.Base(folder.Folder)) {
			return folder
		}
	}
	// Errors in the shared generated service go to the declarations of an owned folder.
	if len(folders) > 0 {
		return folders[0]
	}
	return Folder{}
}

func ownerAt(root, path string, line int, folder Folder) string {
	if filepath.Base(path) == "zz_generated.go" {
		return owner(folder, "")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, nil, 0)
	if err == nil {
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok && function.Recv == nil && files.Position(function.Pos()).Line <= line && line <= files.Position(function.End()).Line {
				return owner(folder, function.Name.Name)
			}
		}
	}
	return owner(folder, "")
}

var positionPattern = regexp.MustCompile(`^(.+\.go):(\d+)(?::\d+)?:\s*(.*)$`)
var rulePattern = regexp.MustCompile(`^\[([^]]+)\]\s*(.*)$`)

func positioned(check, root, text string, folders []Folder) []Finding {
	var result []Finding
	for _, line := range strings.Split(text, "\n") {
		match := positionPattern.FindStringSubmatch(strings.TrimPrefix(strings.TrimSpace(line), "vet: "))
		if match == nil {
			continue
		}
		path := filepath.Clean(match[1])
		if filepath.IsAbs(path) {
			path, _ = filepath.Rel(root, path)
		}
		path = filepath.ToSlash(path)
		number, _ := strconv.Atoi(match[2])
		message := match[3]
		var code *string
		if rule := rulePattern.FindStringSubmatch(message); rule != nil {
			code, message = &rule[1], rule[2]
		}
		folder := folderAt(root, path, folders)
		result = append(result, Finding{check, folder.Folder, &path, &number, code, message, ownerAt(root, path, number, folder)})
	}
	return result
}

func generatorFindings(root, text string, folders []Folder) []Finding {
	var result []Finding
	current := Folder{}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, folder := range folders {
			prefix := "features/" + filepath.Base(folder.Folder)
			if strings.Contains(line, prefix+"/") || strings.Contains(line, prefix+" (feature ") {
				current = folder
				break
			}
		}
		if current.Folder == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "- ") {
			if strings.HasPrefix(trimmed, "Declare it as:") && len(result) > 0 {
				result[len(result)-1].Message += "\n" + trimmed
			}
			continue
		}
		message := strings.TrimPrefix(trimmed, "- ")
		slot := ""
		for _, each := range current.Slots {
			if strings.HasPrefix(message, each.Name+" ") {
				slot = each.Name
				break
			}
		}
		result = append(result, Finding{Check: "generator", Folder: current.Folder, Message: message, Owner: owner(current, slot)})
	}
	if len(result) == 0 {
		result = positioned("generator", root, text, folders)
	}
	return result
}

func toolText(raw []byte) string {
	var lines []string
	scan := bufio.NewScanner(bytes.NewReader(raw))
	scan.Buffer(make([]byte, 4096), 16*1024*1024)
	for scan.Scan() {
		line := scan.Text()
		var event struct {
			Output string `json:"Output"`
		}
		if json.Unmarshal([]byte(line), &event) == nil && event.Output != "" {
			lines = append(lines, event.Output)
		} else {
			lines = append(lines, line+"\n")
		}
	}
	return strings.Join(lines, "")
}

func vetFindings(root string, raw []byte, folders []Folder) []Finding {
	// go vet writes package headers followed by a JSON object of analyzers.
	var result []Finding
	for rest := raw; len(rest) > 0; {
		start := bytes.IndexByte(rest, '{')
		if start < 0 {
			break
		}
		decoder := json.NewDecoder(bytes.NewReader(rest[start:]))
		var packages map[string]map[string][]struct {
			Pos     string `json:"posn"`
			Message string `json:"message"`
		}
		if err := decoder.Decode(&packages); err != nil {
			break
		}
		for _, analyzers := range packages {
			for code, diagnostics := range analyzers {
				for _, diag := range diagnostics {
					findings := positioned("vet", root, diag.Pos+": "+diag.Message, folders)
					for i := range findings {
						value := code
						findings[i].Code = &value
					}
					result = append(result, findings...)
				}
			}
		}
		rest = rest[start+int(decoder.InputOffset()):]
	}
	if len(result) == 0 {
		result = positioned("vet", root, toolText(raw), folders)
	}
	return result
}

func unfinished(root string, folders []Folder) []Finding {
	entries, _ := os.ReadDir(filepath.Join(root, bPath, "features"))
	var result []Finding
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "check" {
			continue
		}
		dir := filepath.Join(bPath, "features", entry.Name())
		if _, err := os.Stat(filepath.Join(root, dir, "REQUEST.md")); err == nil {
			continue
		}
		goFiles, _ := filepath.Glob(filepath.Join(root, dir, "*.go"))
		folder := folderAt(root, dir, folders)
		if len(goFiles) == 0 {
			result = append(result, Finding{Check: "unfinished", Folder: folder.Folder, Message: dir + ": no contracts and no REQUEST.md", Owner: owner(folder, "")})
			continue
		}
		path := filepath.Join(dir, "contracts.go")
		raw, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || !bytes.Contains(raw, []byte("not decided yet")) {
			continue
		}
		files, file, err := parseSource(string(raw))
		start := len(result)
		if err == nil {
			for _, decl := range file.Decls {
				if contractDecl(decl, contractNames(folder)) && strings.Contains(render(files, decl), "not decided yet") {
					result = append(result, Finding{Check: "unfinished", Folder: folder.Folder, File: &path, Message: "a contract is still a stub ('not decided yet')", Owner: owner(folder, decl.(*ast.FuncDecl).Name.Name)})
				}
			}
		}
		if len(result) == start {
			result = append(result, Finding{Check: "unfinished", Folder: folder.Folder, File: &path, Message: "a contract is still a stub ('not decided yet')", Owner: owner(folder, "")})
		}
	}
	return result
}

var testTiming = regexp.MustCompile(` \([0-9.]+s\)$`)

func testFindings(root string, raw []byte, folders []Folder) []Finding {
	messages := map[string]string{}
	var findings []Finding
	scan := bufio.NewScanner(bytes.NewReader(raw))
	scan.Buffer(make([]byte, 4096), 16*1024*1024)
	for scan.Scan() {
		var event struct{ Action, Package, Output, Test string }
		if json.Unmarshal(scan.Bytes(), &event) != nil {
			continue
		}
		for _, line := range strings.Split(strings.TrimSuffix(event.Output, "\n"), "\n") {
			if line == "" || strings.HasPrefix(line, "=== ") || strings.HasPrefix(line, "FAIL\t") || line == "FAIL" {
				continue
			}
			// Elapsed times belong to test events, not to the finding used by the stall rule.
			messages[event.Package] += testTiming.ReplaceAllString(line, "") + "\n"
		}
		if event.Action == "fail" && event.Test == "" {
			path := event.Package
			if i := strings.Index(path, bPath); i >= 0 {
				path = path[i:]
			}
			folder := folderAt(root, path, folders)
			findings = append(findings, Finding{Check: "test", Folder: folder.Folder, Message: messages[event.Package], Owner: owner(folder, "")})
		}
	}
	return findings
}

func Check(ctx context.Context, root string, folders []Folder) ([]Finding, error) {
	var result []Finding
	step := func(check string, dir string, args ...string) bool {
		raw, err := command(ctx, dir, args...)
		if err == nil {
			return true
		}
		var findings []Finding
		switch check {
		case "generator":
			findings = generatorFindings(root, string(raw), folders)
		case "vet":
			findings = vetFindings(root, raw, folders)
		case "test":
			findings = testFindings(root, raw, folders)
		default:
			findings = positioned(check, root, toolText(raw), folders)
		}
		if len(findings) == 0 && len(folders) > 0 {
			findings = []Finding{{Check: check, Folder: folders[0].Folder, Message: string(raw), Owner: owner(folders[0], "")}}
		}
		result = append(result, findings...)
		return false
	}
	if !step("generator", filepath.Join(root, bPath), "go", "generate", "./features") {
		return result, ctx.Err()
	}
	if !step("build", root, "go", "build", "-json", "./...") {
		return result, ctx.Err()
	}
	step("vet", root, "go", "vet", "-json", "./checkout/arms/b/...")
	step("contractcheck", root, "go", "run", "./checkout/arms/b/plus/contractcheck", bPath+"/features")
	result = append(result, unfinished(root, folders)...)
	step("test", root, "go", "test", "-race", "-count=1", "-json", "./checkout/arms/b/features/...")
	return result, ctx.Err()
}
