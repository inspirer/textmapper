package ls

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/inspirer/textmapper/compiler"
	"github.com/inspirer/textmapper/parsers/tm"
	"github.com/inspirer/textmapper/parsers/tm/ast"
	"github.com/inspirer/textmapper/parsers/tm/selector"
	"github.com/inspirer/textmapper/status"
	lsp "go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"go.uber.org/zap"
)

// Server is a language server for Textmapper (see langserver.org). Requests it does not implement
// fail with "method not found", and notifications it does not handle are ignored.
type Server struct {
	root   string
	logger *zap.Logger
	docs   map[string]*document

	lsp.UnimplementedServer
}

type document struct {
	content string
	version int32
}

func NewServer(logger *zap.Logger) *Server {
	return &Server{logger: logger, docs: make(map[string]*document)}
}

func (s *Server) Initialize(ctx context.Context, params *lsp.InitializeParams) (*lsp.InitializeResult, error) {
	folders, _ := params.WorkspaceFolders.Get()
	if len(folders) != 1 {
		return nil, fmt.Errorf("we support only 1 workspace folder, got %v", len(folders))
	}
	s.root = folders[0].URI.FsPath()

	openClose := true
	change := lsp.TextDocumentSyncKindFull
	ret := &lsp.InitializeResult{
		ServerInfo: lsp.ServerInfo{
			Name:    "tm-lsp",
			Version: lsp.NewOptional("0.1"),
		},
		Capabilities: lsp.ServerCapabilities{
			TextDocumentSync: &lsp.TextDocumentSyncOptions{
				OpenClose: &openClose,
				Change:    &change,
			},
			DefinitionProvider: lsp.Boolean(true),
		},
	}
	return ret, nil
}

func (s *Server) DidOpen(ctx context.Context, params *lsp.DidOpenTextDocumentParams) error {
	filename := params.TextDocument.URI.FsPath()
	s.logger.Info("opened",
		zap.String("filename", filename),
		zap.Int32("version", params.TextDocument.Version),
		zap.String("lang", string(params.TextDocument.LanguageID)))

	content := params.TextDocument.Text
	s.docs[filename] = &document{
		version: params.TextDocument.Version,
		content: content,
	}
	return s.typecheck(ctx, params.TextDocument.URI, params.TextDocument.Version, content)
}

func (s *Server) DidSave(ctx context.Context, params *lsp.DidSaveTextDocumentParams) error {
	s.logger.Info("saved", zap.String("filename", params.TextDocument.URI.FsPath()))
	return nil
}

func (s *Server) DidChange(ctx context.Context, params *lsp.DidChangeTextDocumentParams) error {
	filename := params.TextDocument.URI.FsPath()
	if len(params.ContentChanges) == 0 {
		return nil
	}
	// The documents are synced in full: the last change holds the new content.
	change, ok := params.ContentChanges[len(params.ContentChanges)-1].(*lsp.TextDocumentContentChangeWholeDocument)
	if !ok {
		return fmt.Errorf("%s: expected the full content of the document", filename)
	}
	s.docs[filename] = &document{
		version: params.TextDocument.Version,
		content: change.Text,
	}
	return s.typecheck(ctx, params.TextDocument.URI, params.TextDocument.Version, change.Text)
}

func (s *Server) DidClose(ctx context.Context, params *lsp.DidCloseTextDocumentParams) error {
	filename := params.TextDocument.URI.FsPath()
	delete(s.docs, filename)
	s.logger.Info("closed", zap.String("filename", filename))
	return nil
}

func (s *Server) typecheck(ctx context.Context, uri uri.URI, version int32, content string) error {
	var res []lsp.Diagnostic

	_, err := compiler.Compile(ctx, uri.FsPath(), content, compiler.Params{CheckOnly: true, Verbose: true})
	for _, p := range status.FromError(err) {
		rng, _, _ := strings.Cut(content[p.Origin.Offset:p.Origin.EndOffset], "\n")
		res = append(res, lsp.Diagnostic{
			Range: lsp.Range{
				Start: lsp.Position{Line: uint32(p.Origin.Line - 1), Character: uint32(p.Origin.Column - 1)},
				End:   lsp.Position{Line: uint32(p.Origin.Line - 1), Character: uint32(p.Origin.Column - 1 + len(rng))},
			},
			Severity: lsp.DiagnosticSeverityError,
			Message:  lsp.String(p.Msg),
			Source:   lsp.NewOptional("textmapper"),
			Code:     lsp.String("compile"),
		})
	}

	s.logger.Info("typecheck", zap.Int32("version", version), zap.Int("count", len(res)))
	if len(res) == 0 {
		// nil and empty arrays are marshalled differently.
		res = []lsp.Diagnostic{}
	}
	client, ok := lsp.ClientFromContext(ctx)
	if !ok {
		return fmt.Errorf("no client to publish diagnostics to")
	}
	return client.PublishDiagnostics(ctx, &lsp.PublishDiagnosticsParams{
		URI:         uri,
		Version:     lsp.NewOptional(version),
		Diagnostics: res,
	})
}

func keepGoing(err tm.SyntaxError) bool { return true }

func (s *Server) Definition(ctx context.Context, params *lsp.DefinitionParams) (lsp.DefinitionResult, error) {
	filename := params.TextDocument.URI.FsPath()
	doc := s.docs[filename]
	if doc == nil {
		return nil, fmt.Errorf("%s is not opened", filename)
	}

	cursor, err := resolvePosition(doc.content, params.Position)
	if err != nil {
		return nil, err
	}

	ids := collectIDs(ctx, filename, doc.content)
	var curr id
	for _, id := range ids {
		if id.Offset() <= cursor && cursor <= id.Endoffset() {
			curr = id
			break
		}
	}
	kind := curr.Kind()

	var ret, refs []lsp.Location
	if kind > 0 {
		for _, id := range ids {
			if id.Kind() != kind || id.Text() != curr.Text() {
				continue
			}
			if id.IsDecl() {
				ret = append(ret, id.Location(params.TextDocument.URI))
			} else {
				refs = append(refs, id.Location(params.TextDocument.URI))
			}
		}
	}

	if len(ret) != 1 || curr.IsDecl() {
		ret = append(ret, refs...)
	}
	if len(ret) == 0 {
		ret = []lsp.Location{}
	}
	s.logger.Info("definition", zap.String("filename", filename), zap.Int("cursor", cursor), zap.Int("count", len(ret)))
	return lsp.LocationSlice(ret), nil
}

type id struct {
	*ast.Node
	parent tm.NodeType
}

func (id id) IsDecl() bool {
	switch id.parent {
	case tm.LexerState, tm.Nonterm, tm.Lexeme, tm.DirectiveInterface, tm.TemplateParam, tm.InlineParameter:
		return true
	}
	return false
}

func (id id) Kind() int {
	switch id.parent {
	case tm.Symref, tm.Lexeme, tm.Nonterm:
		return 1
	case tm.Stateref, tm.LexerState:
		return 2
	case tm.ReportAs, tm.ReportClause, tm.DirectiveInterface:
		return 3
	case tm.ParamRef, tm.InlineParameter, tm.TemplateParam:
		return 4
	}
	return 0
}

func (id id) Location(uri uri.URI) lsp.Location {
	line, col := id.Node.LineColumn()

	// Note: this function does not handle Unicode correctly
	return lsp.Location{
		URI: uri,
		Range: lsp.Range{
			Start: lsp.Position{Line: uint32(line - 1), Character: uint32(col - 1)},
			End:   lsp.Position{Line: uint32(line - 1), Character: uint32(col - 1 + len(id.Node.Text()))},
		},
	}
}

func collectIDs(ctx context.Context, filename, content string) []id {
	tree, _ := ast.Parse(ctx, filename, content, keepGoing)
	if tree == nil {
		return nil
	}

	var ret []id
	var visitor func(n *ast.Node, parent tm.NodeType)
	visitor = func(n *ast.Node, parent tm.NodeType) {
		if n.Type() == tm.Identifier {
			ret = append(ret, id{n, parent})
		}
		for ch := n.Child(selector.Any); ch.IsValid(); ch = ch.Next(selector.Any) {
			visitor(ch, n.Type())
		}
	}
	visitor(tree.Root(), tree.Root().Type())
	return ret
}

func resolvePosition(content string, pos lsp.Position) (int, error) {
	var ret int
	line := pos.Line
	for line > 0 {
		nl := strings.IndexByte(content[ret:], '\n')
		if nl == -1 {
			return 0, fmt.Errorf("line %v does not exist", pos.Line)
		}
		line--
		ret += nl + 1
	}
	col := pos.Character
	for col > 0 {
		r, w := utf8.DecodeRuneInString(content[ret:])
		if r == '\n' || w == 0 {
			return 0, fmt.Errorf("invalid column %v (line %v)", pos.Character, pos.Line)
		}
		ret += w
		col--
		if r > 0xffff {
			if col == 0 {
				return 0, fmt.Errorf("invalid column %v (line %v): between the utf-16 code units", pos.Character, pos.Line)
			}
			col--
		}
	}
	return ret, nil
}
