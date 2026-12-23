package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// maxFunctionLines is one printed page, the limit in NASA's rule 4.
const maxFunctionLines = 60

// Test_sourceCode_followsPowerOfTen reads our own source code and checks the rules
// a program can judge. People forget rules; a failing test does not.
// The README explains all ten.
func Test_sourceCode_followsPowerOfTen(test *testing.T) {
	filesChecked := 0
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		filesChecked++
		return checkFile(test, path)
	})
	if err != nil {
		test.Fatal(err)
	}
	// Without this, a mistake in the search above would look like success.
	if filesChecked < 10 {
		test.Fatalf("only found %d Go files, so the search is broken", filesChecked)
	}
}

func checkFile(test *testing.T, path string) error {
	test.Helper()
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, path, nil, 0)
	if err != nil {
		return err
	}
	for _, declaration := range file.Decls {
		function, isFunction := declaration.(*ast.FuncDecl)
		if !isFunction || function.Body == nil {
			continue
		}
		name := function.Name.Name
		firstLine := positions.Position(function.Pos()).Line
		lineCount := positions.Position(function.End()).Line - firstLine + 1
		if lineCount > maxFunctionLines {
			test.Errorf("%s:%d: rule 4: %s has %d lines, the limit is %d", path, firstLine, name, lineCount, maxFunctionLines)
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if problem := findProblem(function, node); problem != "" {
				test.Errorf("%s: %s in %s", positions.Position(node.Pos()), problem, name)
			}
			return true
		})
	}
	return nil
}

// findProblem describes the rule that one piece of code breaks, or returns "".
func findProblem(function *ast.FuncDecl, node ast.Node) string {
	switch code := node.(type) {
	case *ast.BranchStmt:
		if code.Tok == token.GOTO {
			return "rule 1: goto"
		}
	case *ast.CallExpr:
		if callsItself(function, code) {
			return "rule 1: recursion"
		}
	case *ast.ForStmt:
		// The game clock is meant to run until shutdown, which rule 2 allows.
		isGameClock := function.Recv != nil && function.Name.Name == "Run"
		if code.Cond == nil && !isGameClock {
			return "rule 2: loop without a limit"
		}
	}
	return ""
}

// callsItself only spots direct recursion. Two functions that call each other in
// a circle would need a much bigger tool.
func callsItself(function *ast.FuncDecl, call *ast.CallExpr) bool {
	switch target := call.Fun.(type) {
	case *ast.Ident:
		return function.Recv == nil && target.Name == function.Name.Name
	case *ast.SelectorExpr:
		// Compare the receiver too, because server.Save calling store.Save is fine.
		owner, isName := target.X.(*ast.Ident)
		if !isName || function.Recv == nil || len(function.Recv.List[0].Names) == 0 {
			return false
		}
		return owner.Name == function.Recv.List[0].Names[0].Name && target.Sel.Name == function.Name.Name
	}
	return false
}
