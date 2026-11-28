// File metadata (manifest mirror):
// Purpose: Exercises the `httpapi_test` package behavior through TestOpenAPITracksAllRegisteredRoutesAndJSONFields, TestOpenAPIRouteIsPublicAndBusinessAPIStillAuthenticates, TestOpenAPIResponseShapesAgainstRealHTTP, TestMaterialUploadHTTPIdempotencyAndExplicitCAS, TestDurableReviewAcceptanceMatchesPublicContract; these checks pin observable state, error handling, or wire/database compatibility for this module.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-15
// Revision: r5
// Copyright: See LICENSE
// End file metadata.

package httpapi_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"contractaudit/internal/apidocs"
	"contractaudit/internal/httpapi"
	"contractaudit/internal/store"
)

func openAPI(t *testing.T) map[string]any {
	t.Helper()
	var spec map[string]any
	if err := json.Unmarshal(apidocs.Document(), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestOpenAPITracksAllRegisteredRoutesAndJSONFields(t *testing.T) {
	spec := openAPI(t)
	file, err := parser.ParseFile(token.NewFileSet(), "server.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The unified probe surface is registered in health.go, so route coverage has
	// to read both files: a probe path the spec declares must be registered
	// there, and the extra aliases it registers are the same surface.
	health, err := parser.ParseFile(token.NewFileSet(), "health.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	governance, err := parser.ParseFile(token.NewFileSet(), "experience_routes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := parser.ParseFile(token.NewFileSet(), "evidence_routes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	workbench, err := parser.ParseFile(token.NewFileSet(), "workbench.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	business, err := parser.ParseFile(token.NewFileSet(), "business.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	legalRoutes, err := parser.ParseFile(token.NewFileSet(), "legal_routes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	contractCitations, err := parser.ParseFile(token.NewFileSet(), "contract_citations.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	manualFindings, err := parser.ParseFile(token.NewFileSet(), "manual_findings.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ruleShadow, err := parser.ParseFile(token.NewFileSet(), "rulepack_shadow.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Contract draft handlers carry a mandatory header-derived idempotency key,
	// so their request structs are local to the HTTP layer rather than store
	// command types. They are still parsed for route coverage: every mounted
	// contract route must appear in the published contract.
	contractDraft, err := parser.ParseFile(token.NewFileSet(), "contract_draft.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Frozen contract version routes are registered in contract_version.go; they
	// are part of the same public contract and must be covered here.
	contractVersion, err := parser.ParseFile(token.NewFileSet(), "contract_version.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	contractApprovalRead, err := parser.ParseFile(token.NewFileSet(), "contract_approval_read.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Contract audit binding routes are registered in contract_audit.go.
	contractAudit, err := parser.ParseFile(token.NewFileSet(), "contract_audit.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// These public registrations and support handler factory are maintained in
	// separate files. Internal receipt handlers are not mounted on the portal mux.
	var extraRoutes []*ast.File
	for _, name := range []string{"contract_fulfillment.go", "contract_payments.go", "contract_assets.go", "contract_signing.go", "contract_sources.go", "context_support.go", "clause_proposal.go"} {
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		extraRoutes = append(extraRoutes, parsed)
	}
	storePackages, err := parser.ParseDir(token.NewFileSet(), "../store", func(info os.FileInfo) bool { return !strings.HasSuffix(info.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]string{}
	handlerName := func(expr ast.Expr) string {
		switch target := expr.(type) {
		case *ast.SelectorExpr:
			return target.Sel.Name
		case *ast.Ident:
			return target.Name
		default:
			return ""
		}
	}
	routeLiteral := func(literal *ast.BasicLit) string {
		route, err := strconv.Unquote(literal.Value)
		if err != nil {
			t.Fatal(err)
		}
		return route
	}
	for _, parsed := range append([]*ast.File{file, health, governance, evidence, legalRoutes, contractCitations, manualFindings, ruleShadow, contractDraft, contractVersion, contractApprovalRead, contractAudit}, extraRoutes...) {
		// Route coverage reads the declarations the server mounts. Both forms
		// are accepted: an explicit HandleFunc, and the shared mountRoutes whose
		// variadic argument is a list of literal routeBinding entries. A
		// duplicated registration fails the check.
		register := func(route, handler string) {
			if handler == "" {
				t.Fatal("route coverage check needs a named handler")
			}
			if _, exists := routes[route]; exists {
				t.Fatalf("duplicate registered route: %s", route)
			}
			routes[route] = handler
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "mountRoutes" {
				if len(call.Args) < 2 {
					t.Fatal("mountRoutes needs a mux followed by route bindings")
				}
				for _, arg := range call.Args[1:] {
					binding, ok := arg.(*ast.CompositeLit)
					if !ok || len(binding.Elts) != 2 {
						t.Fatal("mountRoutes needs literal route bindings")
					}
					literal, ok := binding.Elts[0].(*ast.BasicLit)
					if !ok || literal.Kind != token.STRING {
						t.Fatal("route coverage check needs a literal route pattern")
					}
					register(routeLiteral(literal), handlerName(binding.Elts[1]))
				}
				return true
			}
			if len(call.Args) != 2 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "HandleFunc" {
				return true
			}
			literal, ok := call.Args[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Fatal("route coverage check needs a literal route pattern")
			}
			route := routeLiteral(literal)
			name := handlerName(call.Args[1])
			// Only the two explicitly bound public support commands may use this
			// factory. Unknown expressions still fail the named-handler check.
			if factory, ok := call.Args[1].(*ast.CallExpr); ok && len(factory.Args) == 1 {
				if sel, ok := factory.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "changeSupportGrant" {
					if receiver, ok := sel.X.(*ast.Ident); ok && receiver.Name == "h" {
						if action, ok := factory.Args[0].(*ast.BasicLit); ok && action.Kind == token.STRING {
							value := routeLiteral(action)
							if (value == "approve" || value == "revoke") && route == "POST /api/support-grants/{grantID}/"+value {
								name = sel.Sel.Name
							}
						}
					}
				}
			}
			register(route, name)
			return true
		})
	}
	// Declared internal endpoints are separately mounted on the service mux. Their mux
	// patterns have no method, so derive POST only after checking the actual
	// factory and its method guard. Other service RPCs are outside this check.
	serviceFile, err := parser.ParseFile(token.NewFileSet(), "services.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	receipts := map[string]struct{ factory, option string }{
		"/internal/v1/payment-receipts":             {"paymentReceiptHandler", "PaymentReceiptSources"},
		"/internal/v1/asset-receipts":               {"assetReceiptHandler", "AssetReceiptSources"},
		"/internal/v1/contract-source-observations": {"contractSourceObservationHandler", "ContractSourceCredentials"},
	}
	seenReceipts := map[string]bool{}
	for path, expected := range receipts {
		guarded := false
		for _, source := range extraRoutes {
			for _, decl := range source.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name.Name != expected.factory || fn.Body == nil {
					continue
				}
				for _, stmt := range fn.Body.List {
					ret, ok := stmt.(*ast.ReturnStmt)
					if !ok || len(ret.Results) != 1 {
						continue
					}
					wrap, ok := ret.Results[0].(*ast.CallExpr)
					if !ok || len(wrap.Args) != 1 {
						continue
					}
					selector, ok := wrap.Fun.(*ast.SelectorExpr)
					if !ok || selector.Sel.Name != "HandlerFunc" {
						continue
					}
					pkg, ok := selector.X.(*ast.Ident)
					if !ok || pkg.Name != "http" {
						continue
					}
					callback, ok := wrap.Args[0].(*ast.FuncLit)
					if !ok {
						continue
					}
					for _, statement := range callback.Body.List {
						condition, ok := statement.(*ast.IfStmt)
						if !ok || condition.Else != nil {
							continue
						}
						comparison, ok := condition.Cond.(*ast.BinaryExpr)
						if !ok || comparison.Op != token.NEQ {
							continue
						}
						left, lok := comparison.X.(*ast.SelectorExpr)
						right, rok := comparison.Y.(*ast.SelectorExpr)
						if !lok || !rok {
							continue
						}
						lx, lok := left.X.(*ast.Ident)
						rx, rok := right.X.(*ast.Ident)
						if !lok || !rok || lx.Name != "r" || left.Sel.Name != "Method" || rx.Name != "http" || right.Sel.Name != "MethodPost" {
							continue
						}
						if len(condition.Body.List) < 2 {
							continue
						}
						last := condition.Body.List[len(condition.Body.List)-1]
						if ret, ok := last.(*ast.ReturnStmt); !ok || len(ret.Results) != 0 {
							continue
						}
						for _, inner := range condition.Body.List[:len(condition.Body.List)-1] {
							expr, ok := inner.(*ast.ExprStmt)
							if !ok {
								continue
							}
							call, ok := expr.X.(*ast.CallExpr)
							if !ok || len(call.Args) != 1 {
								continue
							}
							method, ok := call.Fun.(*ast.SelectorExpr)
							if !ok || method.Sel.Name != "WriteHeader" {
								continue
							}
							w, ok := method.X.(*ast.Ident)
							status, sok := call.Args[0].(*ast.SelectorExpr)
							if !ok || w.Name != "w" || !sok {
								continue
							}
							statusPkg, ok := status.X.(*ast.Ident)
							if ok && statusPkg.Name == "http" && status.Sel.Name == "StatusMethodNotAllowed" {
								guarded = true
							}
						}
					}
				}
			}
		}
		if !guarded {
			t.Fatalf("%s lacks its POST method guard", expected.factory)
		}
		ast.Inspect(serviceFile, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || method.Sel.Name != "Handle" {
				return true
			}
			mux, ok := method.X.(*ast.Ident)
			if !ok || mux.Name != "mux" {
				return true
			}
			literal, literalOK := call.Args[0].(*ast.BasicLit)
			actualPath := ""
			if literalOK && literal.Kind == token.STRING {
				actualPath = routeLiteral(literal)
			}
			factory, factoryOK := call.Args[1].(*ast.CallExpr)
			name := ""
			if factoryOK {
				if id, ok := factory.Fun.(*ast.Ident); ok {
					name = id.Name
				}
			}
			if actualPath != path && name != expected.factory {
				return true
			}
			if actualPath != path || name != expected.factory || len(factory.Args) != 2 {
				t.Fatalf("invalid %s registration", path)
			}
			storeArg, ok := factory.Args[0].(*ast.Ident)
			option, optionOK := factory.Args[1].(*ast.SelectorExpr)
			if !ok || storeArg.Name != "st" || !optionOK || option.Sel.Name != expected.option {
				t.Fatalf("invalid %s factory arguments", path)
			}
			opt, ok := option.X.(*ast.Ident)
			if !ok || opt.Name != "opt" || seenReceipts[path] {
				t.Fatalf("invalid or duplicate %s registration", path)
			}
			seenReceipts[path] = true
			key := http.MethodPost + " " + actualPath
			if _, exists := routes[key]; exists {
				t.Fatalf("duplicate registered route: %s", key)
			}
			routes[key] = name
			return true
		})
		if !seenReceipts[path] {
			t.Fatalf("missing %s registration", path)
		}
	}
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	jsonFields := map[string][]string{}
	idempotentHandlers := map[string]bool{}
	types := map[string]*ast.StructType{}
	type storeAlias struct {
		expr ast.Expr
		file *ast.File
	}
	storeAliases := map[string]storeAlias{}
	for _, storeFile := range storePackages["store"].Files {
		for _, decl := range storeFile.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				typ, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if body, ok := typ.Type.(*ast.StructType); ok {
					types[typ.Name.Name] = body
					continue
				}
				if typ.Assign.IsValid() {
					storeAliases[typ.Name.Name] = storeAlias{expr: typ.Type, file: storeFile}
				}
			}
		}
	}
	// Resolve named request DTOs defined anywhere in the HTTP package.
	localPackages, err := parser.ParseDir(token.NewFileSet(), ".", func(info os.FileInfo) bool { return !strings.HasSuffix(info.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	localTypes := map[string]*ast.StructType{}
	for _, source := range localPackages["httpapi"].Files {
		for _, decl := range source.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				typ, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if body, ok := typ.Type.(*ast.StructType); ok {
					localTypes[typ.Name.Name] = body
				}
			}
		}
	}
	// Resolve domain DTOs using the imports of the file that references them.
	// Different files reuse the same local package name for different domains.
	modulePath := ""
	if raw, readErr := os.ReadFile("../../go.mod"); readErr == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if rest, ok := strings.CutPrefix(line, "module "); ok {
				modulePath = strings.TrimSpace(rest)
				break
			}
		}
	}
	externalTypes := map[string]map[string]*ast.StructType{}
	loadExternalTypes := func(importPath string) map[string]*ast.StructType {
		if parsed, ok := externalTypes[importPath]; ok {
			return parsed
		}
		dir := filepath.Join("..", "..", filepath.FromSlash(strings.TrimPrefix(importPath, modulePath+"/")))
		packages, err := parser.ParseDir(token.NewFileSet(), dir, func(info os.FileInfo) bool {
			return !strings.HasSuffix(info.Name(), "_test.go")
		}, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed := map[string]*ast.StructType{}
		for _, pkg := range packages {
			for _, source := range pkg.Files {
				for _, decl := range source.Decls {
					gen, ok := decl.(*ast.GenDecl)
					if !ok {
						continue
					}
					for _, spec := range gen.Specs {
						typ, ok := spec.(*ast.TypeSpec)
						if !ok {
							continue
						}
						if body, ok := typ.Type.(*ast.StructType); ok {
							parsed[typ.Name.Name] = body
						}
					}
				}
			}
		}
		externalTypes[importPath] = parsed
		return parsed
	}
	var requestStruct func(*ast.File, ast.Expr) *ast.StructType
	requestStruct = func(source *ast.File, expr ast.Expr) *ast.StructType {
		switch typ := expr.(type) {
		case *ast.StructType:
			return typ
		case *ast.Ident:
			return localTypes[typ.Name]
		case *ast.SelectorExpr:
			pkg, ok := typ.X.(*ast.Ident)
			if !ok {
				return nil
			}
			if pkg.Name == "store" {
				if body := types[typ.Sel.Name]; body != nil {
					return body
				}
				if alias, ok := storeAliases[typ.Sel.Name]; ok {
					return requestStruct(alias.file, alias.expr)
				}
				return nil
			}
			for _, imp := range source.Imports {
				importPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil || modulePath == "" || !strings.HasPrefix(importPath, modulePath+"/") {
					continue
				}
				name := importPath[strings.LastIndex(importPath, "/")+1:]
				if imp.Name != nil {
					name = imp.Name.Name
				}
				if name == pkg.Name {
					return loadExternalTypes(importPath)[typ.Sel.Name]
				}
			}
		}
		return nil
	}
	fieldsFor := func(body *ast.StructType) []string {
		fields := []string{}
		for _, field := range body.Fields.List {
			if field.Tag == nil {
				t.Fatal("request body field lacks JSON tag")
			}
			tag, err := strconv.Unquote(field.Tag.Value)
			if err != nil {
				t.Fatal(err)
			}
			name := strings.Split(reflect.StructTag(tag).Get("json"), ",")[0]
			if name == "-" {
				continue // server-supplied path/header fields are not decoded from JSON
			}
			if name == "" {
				t.Fatal("request body field lacks JSON name")
			}
			fields = append(fields, name)
		}
		sort.Strings(fields)
		return fields
	}
	contractApproval := localPackages["httpapi"].Files["contract_approval.go"]
	for _, parsed := range append([]*ast.File{file, governance, evidence, workbench, business, manualFindings, ruleShadow, contractDraft, contractVersion, contractAudit, contractApproval}, extraRoutes...) {
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					var name *ast.Ident
					var requestType ast.Expr
					switch fun := call.Fun.(type) {
					case *ast.Ident:
						name = fun
					case *ast.IndexExpr:
						name, _ = fun.X.(*ast.Ident)
						requestType = fun.Index
					case *ast.IndexListExpr:
						name, _ = fun.X.(*ast.Ident)
					}
					if name != nil && (name.Name == "serveClientJSONCommand" || name.Name == "serveGovernanceJSONCommand" || name.Name == "serveClientIdempotentJSONCommand") {
						// The callback's third parameter is the decoded request body.
						if requestType == nil && len(call.Args) > 0 {
							if callback, ok := call.Args[len(call.Args)-1].(*ast.FuncLit); ok && len(callback.Type.Params.List) >= 3 {
								requestType = callback.Type.Params.List[2].Type
							}
						}
						body := requestStruct(parsed, requestType)
						if body == nil {
							t.Fatalf("command request type must be a known struct: %s", fn.Name.Name)
						}
						fields := fieldsFor(body)
						if fn.Name.Name == "createClauseProposal" {
							// The handler accepts the legacy body case_id and overwrites it from the path.
							fields = slices.DeleteFunc(fields, func(name string) bool { return name == "case_id" })
						}
						jsonFields[fn.Name.Name] = fields
						if name.Name == "serveClientIdempotentJSONCommand" {
							idempotentHandlers[fn.Name.Name] = true
						}
					}
				}
				value, ok := node.(*ast.ValueSpec)
				if !ok || len(value.Names) != 1 || value.Names[0].Name != "body" {
					return true
				}
				body := requestStruct(parsed, value.Type)
				if body == nil {
					t.Fatalf("body declaration must use a known struct: %s %T", fn.Name.Name, value.Type)
				}
				jsonFields[fn.Name.Name] = fieldsFor(body)
				return true
			})
		}
	}
	seenIDs := map[string]bool{}
	seenRoutes := map[string]bool{}
	for path, raw := range spec["paths"].(map[string]any) {
		for method, rawOp := range raw.(map[string]any) {
			if method == "parameters" {
				if _, ok := rawOp.([]any); !ok {
					t.Fatalf("path parameters for %s must be an array", path)
				}
				continue
			}
			key := strings.ToUpper(method) + " " + path
			handler, ok := routes[key]
			if !ok {
				t.Fatalf("spec lists an unimplemented route: %s", key)
			}
			seenRoutes[key] = true
			op := rawOp.(map[string]any)
			id, ok := op["operationId"].(string)
			if !ok || id == "" || seenIDs[id] {
				t.Fatalf("missing or duplicate operationId for %s", key)
			}
			seenIDs[id] = true
			if idempotentHandlers[handler] {
				parameters, _ := op["parameters"].([]any)
				if !slices.ContainsFunc(parameters, func(raw any) bool {
					parameter, ok := raw.(map[string]any)
					return ok && parameter["in"] == "header" && parameter["name"] == "Idempotency-Key" && parameter["required"] == true
				}) {
					t.Fatalf("%s must document its required Idempotency-Key header", key)
				}
			}
			if expected, ok := jsonFields[handler]; ok {
				request := op["requestBody"].(map[string]any)
				content := request["content"].(map[string]any)["application/json"].(map[string]any)
				name := strings.TrimPrefix(content["schema"].(map[string]any)["$ref"].(string), "#/components/schemas/")
				schema := schemas[name].(map[string]any)
				props := schema["properties"].(map[string]any)
				actual := []string{}
				for prop := range props {
					actual = append(actual, prop)
				}
				sort.Strings(actual)
				additional, hasAdditional := schema["additionalProperties"]
				// These two published Clause schemas omit the flag. Runtime JSON decoding is strict.
				legacyClauseSchema := handler == "createClauseProposal" || handler == "decideClauseProposal"
				closed := additional == false || (legacyClauseSchema && !hasAdditional)
				if !reflect.DeepEqual(actual, expected) || !closed || request["required"] != true {
					t.Fatalf("%s request shape drift: spec %v, Go %v, required=%v additionalProperties=%v", key, actual, expected, request["required"], additional)
				}
			}
		}
	}
	// The management probe surface (httpapi.HealthPaths) is mounted by every
	// binary and is deliberately not part of the public business contract beyond
	// /health: it must not be exposed through the Portal. This is a narrow
	// exclusion of that one shared metadata surface, not an exemption for API
	// routes — every actual /api operation must still appear in the spec.
	management := map[string]bool{}
	for _, path := range httpapi.HealthPaths {
		management[http.MethodGet+" "+path] = true
	}
	if len(seenRoutes) != len(routes) {
		for route := range routes {
			if seenRoutes[route] || management[route] {
				continue
			}
			t.Errorf("registered route absent from spec: %s", route)
		}
	}
}

func TestOpenAPIRouteIsPublicAndBusinessAPIStillAuthenticates(t *testing.T) {
	w := httptest.NewRecorder()
	httpapi.Handler(nil, httpapi.Options{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("schema metadata unavailable: %d", w.Code)
	}
	api := newAPI(t)
	status, body := api.do(t, http.MethodGet, "/api/cases", nil)
	if status != http.StatusUnauthorized {
		t.Fatal("public metadata must not open business data")
	}
	assertWireSchema(t, openAPI(t), "Error", body)
}

func TestOpenAPIResponseShapesAgainstRealHTTP(t *testing.T) {
	api := newAPI(t)
	spec := openAPI(t)
	status, body := api.do(t, http.MethodPost, "/api/session", map[string]any{"username": "demo-admin", "password": "admin-demo"})
	if status != http.StatusOK {
		t.Fatalf("login %d", status)
	}
	assertWireSchema(t, spec, "Session", body)
	for path, schema := range map[string]string{"/health": "Health", "/api/session": "Session", "/api/settings": "Settings", "/api/cases": "CaseList"} {
		status, body = api.do(t, http.MethodGet, path, nil)
		if status != http.StatusOK {
			t.Fatalf("%s %d", path, status)
		}
		assertWireSchema(t, spec, schema, body)
	}
	status, body = api.do(t, http.MethodPost, "/api/cases", map[string]any{"title": "接口契约回归", "contract_type": "procurement_ict"})
	if status != http.StatusCreated {
		t.Fatalf("create %d", status)
	}
	assertWireSchema(t, spec, "ID", body)
	caseID := body["id"].(string)
	api.upload(t, caseID, "procurement", "source.txt", "text/plain", []byte("采购文件质保36个月。"))
	draftID := api.upload(t, caseID, "draft_contract", "draft.txt", "text/plain", []byte("拟签合同质保24个月。"))
	_, body = api.do(t, http.MethodGet, "/api/cases/"+caseID, nil)
	assertWireSchema(t, spec, "CaseDetail", body)
	_, body = api.do(t, http.MethodPost, "/api/cases/"+caseID+"/reviews", map[string]any{})
	assertWireSchema(t, spec, "ReviewAccepted", body)
	runID := body["id"].(string)
	_, body = api.do(t, http.MethodGet, "/api/cases/"+caseID+"/reviews/"+runID, nil)
	assertWireSchema(t, spec, "Workspace", body)
	finding := body["findings"].([]any)[0].(map[string]any)
	status, _ = api.send(t, http.MethodPost, "/api/cases/"+caseID+"/reviews/"+runID+"/findings/"+finding["id"].(string)+"/decisions",
		map[string]any{"action": "confirm_risk", "reason": "双方原文证据充分", "expected_version": 1}, "contract-test")
	if status != http.StatusNoContent {
		t.Fatalf("decision %d", status)
	}
	_, body = api.do(t, http.MethodGet, "/api/cases/"+caseID+"/reviews/"+runID, nil)
	assertWireSchema(t, spec, "Workspace", body)
	materialID, currentDocumentID := api.materialForCurrentDocument(t, caseID, draftID)
	api.replaceUpload(t, caseID, "draft_contract", "revised.txt", "text/plain", []byte("拟签合同质保36个月。"), materialID, currentDocumentID)
	_, body = api.do(t, http.MethodPost, "/api/cases/"+caseID+"/reviews", map[string]any{})
	nextID := body["id"].(string)
	_, body = api.do(t, http.MethodGet, "/api/cases/"+caseID+"/reviews/"+nextID, nil)
	assertWireSchema(t, spec, "Workspace", body)
	if len(body["revisions"].([]any)) == 0 {
		t.Fatal("test must exercise revision response, not only empty arrays")
	}
}

func TestMaterialUploadHTTPIdempotencyAndExplicitCAS(t *testing.T) {
	api := newAPI(t)
	api.login(t, "demo-admin", "admin-demo")
	_, created := api.do(t, http.MethodPost, "/api/cases", map[string]any{"title": "材料上传HTTP幂等", "contract_type": "procurement_ict"})
	caseID := requiredString(t, created, "id")
	status, first := api.uploadRequest(t, caseID, "draft_contract", "primary.txt", "text/plain", []byte("第一版主合同"), "", "", "", "upload-http-key")
	if status != http.StatusCreated || first["id"] == nil || first["material_id"] == nil || first["version"] != float64(1) || first["replayed"] != false {
		t.Fatalf("upload response omitted stable material identity: status=%d body=%v", status, first)
	}
	materialID, documentID := requiredString(t, first, "material_id"), requiredString(t, first, "id")
	status, replay := api.uploadRequest(t, caseID, "draft_contract", "primary.txt", "text/plain", []byte("第一版主合同"), "", "", "", "upload-http-key")
	if status != http.StatusOK || replay["id"] != documentID || replay["material_id"] != materialID || replay["version"] != float64(1) || replay["replayed"] != true {
		t.Fatalf("upload retry did not return the original response: status=%d first=%v replay=%v", status, first, replay)
	}
	status, conflict := api.uploadRequest(t, caseID, "draft_contract", "primary.txt", "text/plain", []byte("不同内容"), "", "", "", "upload-http-key")
	if status != http.StatusConflict || conflict["error"].(map[string]any)["code"] != "conflict" {
		t.Fatalf("changed payload with reused key should return conflict: status=%d body=%v", status, conflict)
	}
	status, replaced := api.uploadRequest(t, caseID, "draft_contract", "primary-v2.txt", "text/plain", []byte("第二版主合同"), "replace", materialID, documentID, "upload-http-v2")
	if status != http.StatusCreated || replaced["material_id"] != materialID || replaced["version"] != float64(2) || replaced["replayed"] != false {
		t.Fatalf("explicit CAS replacement response: status=%d body=%v", status, replaced)
	}
	status, secondPrimary := api.uploadRequest(t, caseID, "draft_contract", "second.txt", "text/plain", []byte("第二份主合同"), "", "", "", "upload-http-v3")
	primaryError, _ := secondPrimary["error"].(map[string]any)
	if status != http.StatusConflict || primaryError["code"] != "primary_contract_exists" {
		t.Fatalf("default add should reject a second primary contract: status=%d body=%v", status, secondPrimary)
	}
}

func TestDurableReviewAcceptanceMatchesPublicContract(t *testing.T) {
	st, err := store.OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := httptest.NewServer(httpapi.Handler(st, httpapi.Options{Durable: true}))
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	api := &testAPI{base: srv.URL, client: &http.Client{Jar: jar}}
	api.login(t, "demo-admin", "admin-demo")
	_, created := api.do(t, http.MethodPost, "/api/cases", map[string]any{"title": "持久审查受理契约", "contract_type": "procurement_ict"})
	caseID := created["id"].(string)
	api.upload(t, caseID, "procurement", "purchase.txt", "text/plain", []byte("采购文件质保36个月。"))
	api.upload(t, caseID, "draft_contract", "draft.txt", "text/plain", []byte("拟签合同质保24个月。"))
	base := "/api/cases/" + caseID + "/reviews"
	spec := openAPI(t)
	checkResponse := func(path string, expected, status int, body map[string]any) {
		t.Helper()
		if status != expected {
			t.Fatalf("%s: HTTP %d, want %d: %v", path, status, expected, body)
		}
		operation := spec["paths"].(map[string]any)[path].(map[string]any)["post"].(map[string]any)
		response, ok := operation["responses"].(map[string]any)[strconv.Itoa(status)].(map[string]any)
		if !ok {
			t.Errorf("%s: actual HTTP %d response is absent from the public contract", path, status)
			return
		}
		schema := response["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		if err := wireShape(schema, body, spec["components"].(map[string]any)["schemas"].(map[string]any), path); err != nil {
			t.Error(err)
		}
	}
	durablePost := func(path string) (int, map[string]any) {
		status, raw := api.bytes(t, http.MethodPost, path, strings.NewReader("{}"), "application/json")
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("POST %s returned invalid JSON: %v", path, err)
		}
		return status, body
	}
	status, accepted := durablePost(base)
	checkResponse("/api/cases/{caseID}/reviews", http.StatusAccepted, status, accepted)
	runID, attemptID, jobID := accepted["id"].(string), accepted["attempt_id"].(string), accepted["job_id"].(string)
	status, retried := durablePost(base + "/" + runID + "/retry")
	checkResponse("/api/cases/{caseID}/reviews/{runID}/retry", http.StatusAccepted, status, retried)
	if retried["id"] != runID || retried["attempt_id"] != attemptID || retried["job_id"] != jobID {
		t.Fatalf("retry of an active durable review must return its existing job acceptance: %v", retried)
	}
}

// This checks the JSON Schema keywords used by this contract against live wire
// payloads. It is deliberately a small test helper, not a general OAS validator.
func assertWireSchema(t *testing.T, spec map[string]any, name string, payload any) {
	t.Helper()
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	if err := wireShape(schemas[name].(map[string]any), payload, schemas, name); err != nil {
		t.Fatal(err)
	}
}

func wireShape(schema map[string]any, value any, schemas map[string]any, path string) error {
	if raw, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(raw, "#/components/schemas/")
		return wireShape(schemas[name].(map[string]any), value, schemas, path)
	}
	if nullable, _ := schema["nullable"].(bool); nullable && value == nil {
		return nil
	}
	if options, ok := schema["anyOf"].([]any); ok {
		matched := false
		reasons := make([]string, 0, len(options))
		for _, option := range options {
			err := wireShape(option.(map[string]any), value, schemas, path)
			if err == nil {
				matched = true
				break
			}
			reasons = append(reasons, err.Error())
		}
		if !matched {
			return fmt.Errorf("%s: no anyOf branch matches (%s)", path, strings.Join(reasons, "; "))
		}
	}
	if c, ok := schema["const"]; ok && !reflect.DeepEqual(c, value) {
		return fmt.Errorf("%s: expected const %v, got %v", path, c, value)
	}
	if values, ok := schema["enum"].([]any); ok {
		found := false
		for _, candidate := range values {
			found = found || reflect.DeepEqual(candidate, value)
		}
		if !found {
			return fmt.Errorf("%s: %v not in enum %v", path, value, values)
		}
	}
	if types, ok := schema["type"].([]any); ok {
		if len(types) == 0 {
			return fmt.Errorf("%s: JSON Schema type union is empty", path)
		}
		names := make([]string, 0, len(types))
		seen := make(map[string]bool, len(types))
		for _, rawType := range types {
			name, ok := rawType.(string)
			if !ok || !wireSchemaTypeName(name) {
				return fmt.Errorf("%s: invalid JSON Schema type %v", path, rawType)
			}
			if seen[name] {
				return fmt.Errorf("%s: duplicate JSON Schema type %q", path, name)
			}
			seen[name] = true
			names = append(names, name)
		}
		matched := false
		reasons := make([]string, 0, len(names))
		for _, name := range names {
			if !wireSchemaTypeMatches(name, value) {
				continue
			}
			matched = true
			branch := make(map[string]any, len(schema))
			maps.Copy(branch, schema)
			branch["type"] = name
			if err := wireShape(branch, value, schemas, path); err == nil {
				return nil
			} else {
				reasons = append(reasons, err.Error())
			}
		}
		if !matched {
			return fmt.Errorf("%s: value of type %T is not in JSON Schema type union %v", path, value, names)
		}
		return fmt.Errorf("%s: no JSON Schema type union branch matches (%s)", path, strings.Join(reasons, "; "))
	}

	schemaType, hasType := schema["type"]
	if !hasType {
		schemaType = wireSchemaTypeForValue(value)
		if schemaType == "" {
			return fmt.Errorf("%s: unsupported JSON value type %T", path, value)
		}
	}

	switch schemaType {
	case "null":
		if value != nil {
			return fmt.Errorf("%s: expected null", path)
		}
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: expected object", path)
		}
		if required, ok := schema["required"].([]any); ok {
			for _, field := range required {
				if _, exists := object[field.(string)]; !exists {
					return fmt.Errorf("%s: missing required %s", path, field)
				}
			}
		}
		properties, _ := schema["properties"].(map[string]any)
		for field, child := range object {
			if property, exists := properties[field]; exists {
				if err := wireShape(property.(map[string]any), child, schemas, path+"."+field); err != nil {
					return err
				}
			} else if schema["additionalProperties"] == false {
				return fmt.Errorf("%s: undocumented field %s", path, field)
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s: expected array", path)
		}
		for i, item := range items {
			if err := wireShape(schema["items"].(map[string]any), item, schemas, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s: expected string", path)
		}
		if min, ok := schema["minLength"].(float64); ok && utf8.RuneCountInString(s) < int(min) {
			return fmt.Errorf("%s: string too short", path)
		}
		if max, ok := schema["maxLength"].(float64); ok && utf8.RuneCountInString(s) > int(max) {
			return fmt.Errorf("%s: string too long", path)
		}
		if schema["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
				return fmt.Errorf("%s: invalid timestamp", path)
			}
		}
	case "number":
		n, ok := value.(float64)
		if !ok {
			return fmt.Errorf("%s: expected number", path)
		}
		if min, ok := schema["minimum"].(float64); ok && n < min {
			return fmt.Errorf("%s: number below minimum", path)
		}
	case "integer":
		n, ok := value.(float64)
		if !ok || math.Trunc(n) != n {
			return fmt.Errorf("%s: expected integer", path)
		}
		if min, ok := schema["minimum"].(float64); ok && n < min {
			return fmt.Errorf("%s: integer below minimum", path)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s: expected boolean", path)
		}
	default:
		return fmt.Errorf("%s: unsupported test schema type %v", path, schemaType)
	}
	return nil
}

func wireSchemaTypeForValue(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	default:
		return ""
	}
}

func wireSchemaTypeName(name string) bool {
	switch name {
	case "null", "object", "array", "string", "number", "integer", "boolean":
		return true
	default:
		return false
	}
}

func wireSchemaTypeMatches(name string, value any) bool {
	switch name {
	case "null":
		return value == nil
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		n, ok := value.(float64)
		return ok && math.Trunc(n) == n
	case "boolean":
		_, ok := value.(bool)
		return ok
	default:
		return false
	}
}

func TestWireShapeSupportsJSONSchemaTypeUnionsAndNull(t *testing.T) {
	schema := map[string]any{"type": []any{"string", "null"}, "format": "date-time"}
	for _, value := range []any{nil, "2026-10-24T12:00:00Z"} {
		if err := wireShape(schema, value, map[string]any{}, "value"); err != nil {
			t.Errorf("valid nullable value %v rejected: %v", value, err)
		}
	}
	for _, value := range []any{float64(1), true, "not-a-date"} {
		if err := wireShape(schema, value, map[string]any{}, "value"); err == nil {
			t.Errorf("invalid nullable value %v accepted", value)
		}
	}
	if err := wireShape(map[string]any{"type": []any{"string", "string"}}, "value", map[string]any{}, "value"); err == nil {
		t.Fatal("duplicate JSON Schema union types were accepted")
	}
	nullableInteger := map[string]any{"anyOf": []any{
		map[string]any{"type": "integer", "minimum": float64(0)},
		map[string]any{"type": "null"},
	}}
	for _, value := range []any{nil, float64(0)} {
		if err := wireShape(nullableInteger, value, map[string]any{}, "queue.oldest_wait_ms"); err != nil {
			t.Errorf("valid nullable integer %v rejected: %v", value, err)
		}
	}
	for _, value := range []any{float64(-1), "invalid"} {
		if err := wireShape(nullableInteger, value, map[string]any{}, "queue.oldest_wait_ms"); err == nil {
			t.Errorf("invalid nullable integer %v accepted", value)
		}
	}
}

// TestEveryPublicOperationHasExactlyOneOwningService pins the edge contract:
// the public OpenAPI operation set is partitioned by the shared routing table,
// so no operation is owned twice or left ownerless. Probe paths are served
// locally by every binary and are never proxied.
func TestEveryPublicOperationHasExactlyOneOwningService(t *testing.T) {
	spec := openAPI(t)
	paths, ok := spec["paths"].(map[string]any)
	if !ok {
		t.Fatal("spec has no paths object")
	}
	probes := map[string]bool{}
	for _, path := range httpapi.HealthPaths {
		probes[path] = true
	}
	roles := []string{"core", "document", "execution"}
	checked := 0
	for path, entry := range paths {
		if probes[path] {
			continue
		}
		operations, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("path %s is not an object", path)
		}
		for method := range operations {
			switch method {
			case "get", "post", "put", "delete", "patch":
			default:
				continue
			}
			owners := 0
			for _, role := range roles {
				if httpapi.OperationOwnedBy(role, strings.ToUpper(method), path) {
					owners++
				}
			}
			wantOwners := 1
			if strings.HasPrefix(path, "/internal/") {
				// Service-authenticated callbacks are documented but never edge-routed.
				wantOwners = 0
			}
			if owners != wantOwners {
				t.Errorf("%s %s is owned by %d services, want %d", strings.ToUpper(method), path, owners, wantOwners)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no public operation was checked")
	}
}
