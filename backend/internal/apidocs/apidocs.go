// Package apidocs holds the generated documentation of the JSON API (slice 1D.21; REQ-TECH-RPC-015, API-AND-MCP §6):
// openapi.json, methods.json and llms.txt, and the guides of the MCP server. backend/tools/apidocs writes them from the proto comments and from authz
// (ci/gen.sh); the generated code gate fails when they differ from the sources. Never edit them by hand.
package apidocs

import _ "embed"

// OpenAPI is the OpenAPI 3.1 document of every unary RPC.
//
//go:embed openapi.json
var OpenAPI []byte

// Methods is the data of the page /api/docs: one entry per method.
//
//go:embed methods.json
var Methods []byte

// LLMS is /llms.txt, the short guide for an AI tool.
//
//go:embed llms.txt
var LLMS []byte

// The guides of the MCP server (slice 1D.22; API-AND-MCP §7): copies of docs/api/README.md, of its section on errors
// and warnings, of docs/GLOSSARY.md and of the personas of PROFILES §1.
var (
	//go:embed guide-start.md
	GuideStart []byte
	//go:embed guide-warnings.md
	GuideWarnings []byte
	//go:embed guide-import.md
	GuideImport []byte
	//go:embed guide-glossary.md
	GuideGlossary []byte
	//go:embed personas.md
	Personas []byte
)
