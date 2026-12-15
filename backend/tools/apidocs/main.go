// Command apidocs writes the API documentation (slice 1D.21; REQ-TECH-RPC-015, API-AND-MCP §6): openapi.json (OpenAPI
// 3.1), methods.json (the data of the page /api/docs and of the MCP tools of slice 1D.22) and llms.txt, from the buf
// image of proto/ with its comments and from the rules of authz. ci/gen.sh runs it after buf generate; the generated
// code gate fails when the checked-in files differ.
//
//	go run ./tools/apidocs -image image.binpb -out internal/apidocs -no-errors ../ci/apidocs-no-errors.txt \
//	  -guide ../docs/api/README.md -glossary ../docs/GLOSSARY.md -profiles ../docs/user-profiles/PROFILES.md
//
// With -guide it also copies the guides of the MCP server (guides.go).
//
// It fails (and writes nothing) when an RPC has no rule in authz or no comment, when the comment of an RPC names no
// gRPC code and the RPC is not on the -no-errors list, or when that list holds an RPC that does name one.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

func main() {
	image := flag.String("image", "", "the buf image with source info (buf build -o)")
	out := flag.String("out", "internal/apidocs", "the directory the files go to")
	noErrors := flag.String("no-errors", "", "the list of RPCs whose comment names no error code")
	readme := flag.String("guide", "", "docs/api/README.md: the guides of the MCP server come from it (slice 1D.22)")
	glossary := flag.String("glossary", "", "docs/GLOSSARY.md")
	profiles := flag.String("profiles", "", "docs/user-profiles/PROFILES.md: its personas")
	flag.Parse()
	roleCount = len(authz.RoleNames())
	if *image == "" {
		fmt.Fprintln(os.Stderr, "apidocs: -image is required")
		os.Exit(2)
	}
	var guides []guide
	if *readme != "" {
		var err error
		if guides, err = guideFiles(*readme, *glossary, *profiles); err != nil {
			fmt.Fprintln(os.Stderr, "apidocs:", err)
			os.Exit(1)
		}
	}
	if err := run(*image, *out, *noErrors, authzRights); err != nil {
		fmt.Fprintln(os.Stderr, "apidocs:", err)
		os.Exit(1)
	}
	if err := writeGuides(*out, guides); err != nil {
		fmt.Fprintln(os.Stderr, "apidocs:", err)
		os.Exit(1)
	}
}

// authzRights is what the documentation says about an RPC, from authz.
func authzRights(fullMethod string) (Rights, bool) {
	action, ok := authz.RPCAction(fullMethod)
	if !ok {
		return Rights{}, false
	}
	return Rights{
		Action: string(action), Row: authz.ActionRow(fullMethod), Roles: authz.AllowedRoles(fullMethod),
		ReadOnly: authz.ReadOnlyRPC(fullMethod), BrowserOnly: authz.BrowserOnlyRPC(fullMethod), StepUp: authz.StepUpRPC(fullMethod), StepUpWhen: authz.StepUpCondition(fullMethod),
	}, true
}

func readList(path string) (map[string]bool, error) {
	out := map[string]bool{}
	if path == "" {
		return out, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out[line] = true
	}
	return out, sc.Err()
}

func run(image, out, noErrors string, rights RightsFunc) error {
	raw, err := os.ReadFile(image)
	if err != nil {
		return err
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &set); err != nil {
		return fmt.Errorf("reading the image: %w", err)
	}
	files, err := protodesc.NewFiles(&set)
	if err != nil {
		return fmt.Errorf("reading the image: %w", err)
	}
	exempt, err := readList(noErrors)
	if err != nil {
		return err
	}
	docs, problems, err := build(files, rights, "$SCHULKERN_URL")
	if err != nil {
		return err
	}
	problems = append(problems, errorProblems(docs, exempt)...)
	if len(problems) > 0 {
		return fmt.Errorf("the API documentation is incomplete:\n  %s", strings.Join(problems, "\n  "))
	}
	api, err := openAPI(docs)
	if err != nil {
		return err
	}
	methods, err := json.MarshalIndent(map[string]any{"version": 1, "methods": docs.Methods}, "", " ")
	if err != nil {
		return err
	}
	for name, body := range map[string][]byte{"openapi.json": api, "methods.json": methods, "llms.txt": llmsText(docs)} {
		if err := os.WriteFile(filepath.Join(out, name), append(body, '\n'), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// errorProblems is the comment gate for the errors: every RPC comment names a gRPC code (INVALID_ARGUMENT,
// NOT_FOUND, ...) or the RPC is on the list of those that raise none of their own; a stale entry fails too.
func errorProblems(d *Docs, exempt map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range d.Methods {
		full := m.FullMethod()
		seen[full] = true
		switch {
		case len(m.Codes) == 0 && !exempt[full]:
			out = append(out, full+": the comment names no error code (INVALID_ARGUMENT, NOT_FOUND, ...); name them, or list the RPC in ci/apidocs-no-errors.txt")
		case len(m.Codes) > 0 && exempt[full]:
			out = append(out, full+": the comment names an error code but the RPC is on ci/apidocs-no-errors.txt; remove it from the list")
		}
	}
	for full := range exempt {
		if !seen[full] {
			out = append(out, full+": on ci/apidocs-no-errors.txt but no RPC of the API")
		}
	}
	sort.Strings(out)
	return out
}
