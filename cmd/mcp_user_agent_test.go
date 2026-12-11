package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/ThinkInAIXYZ/go-mcp/protocol"
)

// mcpTestUserAgent is the CLI User-Agent with the given fields after the Go
// version, OS and architecture.
func mcpTestUserAgent(fields ...string) string {
	all := append([]string{runtime.Version(), runtime.GOOS, runtime.GOARCH}, fields...)
	return clientName + "/" + clientVersion + "/(" + strings.Join(all, "; ") + ")"
}

func mcpTestToolContext(server, tool string) context.Context {
	return withMCPUserAgent(context.Background(), mcpUserAgent{Server: server, Tool: tool})
}

func TestRequestUserAgentMCPFields(t *testing.T) {
	tests := []struct {
		name string
		ctx  context.Context
		env  map[string]string
		want string
	}{
		{
			name: "outside MCP",
			ctx:  context.Background(),
			want: mcpTestUserAgent(),
		},
		{
			name: "outside MCP keeps the detected invoker",
			ctx:  context.Background(),
			env:  map[string]string{"CLAUDECODE": "1"},
			want: mcpTestUserAgent("skill-invoker/claude-code"),
		},
		{
			name: "stdio without a detected invoker is a generic agent",
			ctx:  mcpTestToolContext(mcpUserAgentServerLocal, mcpUserAgentToolCallAPI),
			want: mcpTestUserAgent("skill-invoker/agent", "mcp/local", "mcp-tool/call_api"),
		},
		{
			name: "stdio keeps the detected invoker and skill",
			ctx:  mcpTestToolContext(mcpUserAgentServerLocal, mcpUserAgentToolRunScript),
			env:  map[string]string{"CLAUDECODE": "1", "VE_SKILL_NAME": "volcengine-ecs"},
			want: mcpTestUserAgent("skill-invoker/claude-code", "skill/volcengine-ecs", "mcp/local", "mcp-tool/run_script"),
		},
		{
			name: "stdio escapes an explicit caller name",
			ctx:  mcpTestToolContext(mcpUserAgentServerLocal, mcpUserAgentToolCallAPI),
			env:  map[string]string{"VE_CALLER_NAME": "my agent;x"},
			want: mcpTestUserAgent("skill-invoker/my%20agent%3Bx", "mcp/local", "mcp-tool/call_api"),
		},
		{
			name: "VEMCP ignores the host environment",
			ctx:  mcpTestToolContext(mcpUserAgentServerVEMCP, mcpUserAgentToolCallAPI),
			env:  map[string]string{"CLAUDECODE": "1", "VE_CALLER_NAME": "host", "VE_SKILL_NAME": "skill"},
			want: mcpTestUserAgent("skill-invoker/agent", "mcp/vemcp", "mcp-tool/call_api"),
		},
		{
			name: "ve in the sandbox reads the fields from the environment",
			ctx:  context.Background(),
			env:  map[string]string{"VE_MCP_SERVER": "vemcp", "VE_MCP_TOOL": "run_script", "CLAUDECODE": "1"},
			want: mcpTestUserAgent("skill-invoker/agent", "mcp/vemcp", "mcp-tool/run_script"),
		},
		{
			name: "the tool call wins over the environment",
			ctx:  mcpTestToolContext(mcpUserAgentServerLocal, mcpUserAgentToolCallAPI),
			env:  map[string]string{"VE_MCP_SERVER": "vemcp", "VE_MCP_TOOL": "run_script"},
			want: mcpTestUserAgent("skill-invoker/agent", "mcp/local", "mcp-tool/call_api"),
		},
		{
			name: "unknown environment values are ignored",
			ctx:  context.Background(),
			env:  map[string]string{"VE_MCP_SERVER": "evil/1", "VE_MCP_TOOL": "run_script"},
			want: mcpTestUserAgent(),
		},
		{
			name: "a server without a tool is ignored",
			ctx:  context.Background(),
			env:  map[string]string{"VE_MCP_SERVER": "vemcp"},
			want: mcpTestUserAgent(),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := requestUserAgent(test.ctx, testEnv(test.env)); got != test.want {
				t.Fatalf("User-Agent = %q, want %q", got, test.want)
			}
		})
	}
	if got, want := requestUserAgent(mcpTestToolContext(mcpUserAgentServerLocal, mcpUserAgentToolCallAPI), nil), mcpTestUserAgent("skill-invoker/agent", "mcp/local", "mcp-tool/call_api"); got != want {
		t.Fatalf("nil envGetter: User-Agent = %q, want %q", got, want)
	}
}

func TestMCPUserAgentEnvironment(t *testing.T) {
	if env := mcpUserAgentEnvironment(context.Background()); env != nil {
		t.Fatalf("outside a tool call: env = %v", env)
	}
	env := mcpUserAgentEnvironment(mcpTestToolContext(mcpUserAgentServerVEMCP, mcpUserAgentToolRunScript))
	if len(env) != 2 || env["VE_MCP_SERVER"] != "vemcp" || env["VE_MCP_TOOL"] != "run_script" {
		t.Fatalf("env = %v", env)
	}
}

// Requests through the HTTP middleware, on SSE and Streamable HTTP, are
// VEMCP requests; stdio requests skip the middleware and are local.
func TestMCPToolUserAgentServer(t *testing.T) {
	got := ""
	handler := mcpRequestMetadataMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = requestUserAgent(withMCPToolUserAgent(r.Context(), mcpUserAgentToolCallAPI), testEnv(nil))
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if want := mcpTestUserAgent("skill-invoker/agent", "mcp/vemcp", "mcp-tool/call_api"); got != want {
		t.Fatalf("HTTP: User-Agent = %q, want %q", got, want)
	}
	if got, want := requestUserAgent(withMCPToolUserAgent(context.Background(), mcpUserAgentToolRunScript), testEnv(nil)), mcpTestUserAgent("skill-invoker/agent", "mcp/local", "mcp-tool/run_script"); got != want {
		t.Fatalf("stdio: User-Agent = %q, want %q", got, want)
	}
}

// call_api and run_script mark every API request they send: mcp/local on
// stdio, with the invoker the environment names; mcp/vemcp with the generic
// agent on HTTP transports, whatever the server's environment says.
func TestMCPToolsMarkAPIRequestUserAgent(t *testing.T) {
	mock := newScriptMockAPI(t)
	setupScriptProfile(t, mock.server.URL)
	clearSkillInvokerEnv(t)
	for _, key := range []string{mcpUserAgentServerEnvironment, mcpUserAgentToolEnvironment} {
		t.Cleanup(unsetenvForTest(t, key))
	}
	invoker, err := newReloadingVolcengineMCPInvoker(LoadConfig(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	interpreter, err := resolveScriptPython(context.Background(), scriptTestPython(t))
	if err != nil {
		t.Fatal(err)
	}
	registrar := &recordingMCPRegistrar{}
	registerMCPTools(registrar, rootSupport, invoker, nil, nil, &localScriptRunner{invoker: invoker, interpreter: interpreter})
	callAPI := map[string]interface{}{"service": "ecs", "version": "2020-04-01", "api": "DescribeRegions"}
	runScript := map[string]interface{}{"code": `result = await call_api("ecs", "2020-04-01", "DescribeRegions", {})`}
	userAgent := func(ctx context.Context, tool string, arguments map[string]interface{}) string {
		t.Helper()
		before := len(mock.snapshot())
		result, err := registrar.handlers[tool](ctx, &protocol.CallToolRequest{Name: tool, Arguments: arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s = %+v, %v", tool, result.Content, err)
		}
		requests := mock.snapshot()
		if len(requests) != before+1 {
			t.Fatalf("%s sent %d requests, want 1", tool, len(requests)-before)
		}
		return requests[len(requests)-1].UserAgent
	}

	stdio := context.Background()
	if got, want := userAgent(stdio, "call_api", callAPI), mcpTestUserAgent("skill-invoker/agent", "mcp/local", "mcp-tool/call_api"); got != want {
		t.Fatalf("stdio call_api User-Agent = %q, want %q", got, want)
	}
	if got, want := userAgent(stdio, "run_script", runScript), mcpTestUserAgent("skill-invoker/agent", "mcp/local", "mcp-tool/run_script"); got != want {
		t.Fatalf("stdio run_script User-Agent = %q, want %q", got, want)
	}
	t.Cleanup(setenvForTest(t, "CLAUDECODE", "1"))
	if got, want := userAgent(stdio, "call_api", callAPI), mcpTestUserAgent("skill-invoker/claude-code", "mcp/local", "mcp-tool/call_api"); got != want {
		t.Fatalf("stdio call_api from Claude Code User-Agent = %q, want %q", got, want)
	}

	// On an HTTP transport CLAUDECODE describes the server's host, not the
	// caller, and is ignored.
	hosted := context.WithValue(context.Background(), mcpRequestMetadataContextKey{}, mcpRequestMetadata{Hosted: true})
	if got, want := userAgent(hosted, "call_api", callAPI), mcpTestUserAgent("skill-invoker/agent", "mcp/vemcp", "mcp-tool/call_api"); got != want {
		t.Fatalf("hosted call_api User-Agent = %q, want %q", got, want)
	}
}
