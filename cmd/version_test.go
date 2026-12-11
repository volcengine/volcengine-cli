package cmd

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/volcengine/volcengine-go-sdk/volcengine/request"
)

func TestClientUserAgentDefault(t *testing.T) {
	got := clientUserAgent(testEnv(nil))
	want := clientName + "/" + clientVersion + "/(" + runtime.Version() + "; " + runtime.GOOS + "; " + runtime.GOARCH + ")"
	if got != want {
		t.Fatalf("clientUserAgent() = %q, want %q", got, want)
	}
}

func TestClientUserAgentDefaultWithNilEnvGetter(t *testing.T) {
	got := clientUserAgent(nil)
	want := clientName + "/" + clientVersion + "/(" + runtime.Version() + "; " + runtime.GOOS + "; " + runtime.GOARCH + ")"
	if got != want {
		t.Fatalf("clientUserAgent(nil) = %q, want %q", got, want)
	}
}

func TestClientUserAgentCallerAndSkillEnvironment(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		metadata string
	}{
		{
			name: "explicit caller overrides automatic detection",
			env: map[string]string{
				"VE_CALLER_TYPE": "ai_agent",
				"VE_CALLER_NAME": "custom-agent",
				"VE_SKILL_NAME":  "volcengine-ecs",
				"CLAUDECODE":     "1",
				"CODEX_CI":       "1",
			},
			metadata: "skill-invoker/custom-agent; skill/volcengine-ecs",
		},
		{
			name: "agent without a skill",
			env: map[string]string{
				"VE_CALLER_TYPE": "ai_agent",
				"VE_CALLER_NAME": "custom-agent",
			},
			metadata: "skill-invoker/custom-agent",
		},
		{
			name: "caller type is case insensitive and names are trimmed",
			env: map[string]string{
				"VE_CALLER_TYPE": " AI_AGENT ",
				"VE_CALLER_NAME": " Custom-Agent_1.0 ",
				"VE_SKILL_NAME":  " volcengine-ecs ",
			},
			metadata: "skill-invoker/Custom-Agent_1.0; skill/volcengine-ecs",
		},
		{
			name: "missing caller name uses automatic detection",
			env: map[string]string{
				"VE_CALLER_TYPE": "ai_agent",
				"VE_SKILL_NAME":  "volcengine-ecs",
				"CODEX_CI":       "1",
			},
			metadata: "skill-invoker/codex; skill/volcengine-ecs",
		},
		{
			name: "blank caller name uses generic agent fallback",
			env: map[string]string{
				"VE_CALLER_TYPE": "ai_agent",
				"VE_CALLER_NAME": " \t ",
				"VE_SKILL_NAME":  "volcengine-ecs",
			},
			metadata: "skill-invoker/agent; skill/volcengine-ecs",
		},
		{
			name: "explicit agent with no name or skill",
			env: map[string]string{
				"VE_CALLER_TYPE": "ai_agent",
				"VE_SKILL_NAME":  " \t ",
			},
			metadata: "skill-invoker/agent",
		},
		{
			name: "automatic agent detection can include a skill",
			env: map[string]string{
				"VE_SKILL_NAME": "volcengine-ecs",
				"CODEX_CI":      "1",
			},
			metadata: "skill-invoker/codex; skill/volcengine-ecs",
		},
		{
			name: "caller name alone overrides detection",
			env: map[string]string{
				"VE_CALLER_TYPE": " ",
				"VE_CALLER_NAME": "custom-agent",
				"CODEX_CI":       "1",
			},
			metadata: "skill-invoker/custom-agent",
		},
		{
			name: "caller name and skill do not require a caller type",
			env: map[string]string{
				"VE_CALLER_NAME": "custom-agent",
				"VE_SKILL_NAME":  "volcengine-ecs",
			},
			metadata: "skill-invoker/custom-agent; skill/volcengine-ecs",
		},
		{
			name: "caller name takes priority over caller type and inherited markers",
			env: map[string]string{
				"VE_CALLER_TYPE": "human",
				"VE_CALLER_NAME": "custom-agent",
				"VE_SKILL_NAME":  "volcengine-ecs",
				"CODEX_CI":       "1",
			},
			metadata: "skill-invoker/custom-agent; skill/volcengine-ecs",
		},
		{
			name: "blank caller name falls back to detection regardless of caller type",
			env: map[string]string{
				"VE_CALLER_TYPE": "human",
				"VE_CALLER_NAME": " \t ",
				"VE_SKILL_NAME":  "volcengine-ecs",
				"CODEX_CI":       "1",
			},
			metadata: "skill-invoker/codex; skill/volcengine-ecs",
		},
		{
			name: "unknown caller type alone is not treated as an agent",
			env: map[string]string{
				"VE_CALLER_TYPE": "automation",
				"VE_SKILL_NAME":  "volcengine-ecs",
			},
		},
		{
			name: "metadata separators and header control characters are escaped",
			env: map[string]string{
				"VE_CALLER_TYPE": "ai_agent",
				"VE_CALLER_NAME": "custom/agent;()\\",
				"VE_SKILL_NAME":  "volcengine/ecs\r\nInjected: yes",
			},
			metadata: "skill-invoker/custom%2Fagent%3B%28%29%5C; skill/volcengine%2Fecs%0D%0AInjected:%20yes",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := clientUserAgent(testEnv(tt.env))
			want := clientName + "/" + clientVersion + "/(" + runtime.Version() + "; " + runtime.GOOS + "; " + runtime.GOARCH
			if tt.metadata != "" {
				want += "; " + tt.metadata
			}
			want += ")"
			if got != want {
				t.Fatalf("clientUserAgent() = %q, want %q", got, want)
			}
		})
	}
}

func TestDetectSkillInvokers(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{
			name: "doubao office app id",
			env:  map[string]string{"DOUBAO_OFFICE_APP_ID": "app-id"},
			want: []string{"doubao"},
		},
		{
			name: "doubao office agent name",
			env:  map[string]string{"DOUBAO_OFFICE_AGENT_NAME": "agent-name"},
			want: []string{"doubao"},
		},
		{
			name: "doubao aily signature",
			env:  map[string]string{"AILY_SIGNATURE": "signature"},
			want: []string{"doubao"},
		},
		{
			name: "github copilot cli",
			env:  map[string]string{"COPILOT_CLI": "1"},
			want: []string{"github-copilot"},
		},
		{
			name: "github copilot cli trims whitespace",
			env:  map[string]string{"COPILOT_CLI": " 1 "},
			want: []string{"github-copilot"},
		},
		{
			name: "cline active ignores empty marker value",
			env:  map[string]string{"CLINE_ACTIVE": ""},
			want: []string{"cline"},
		},
		{
			name: "cline connector launch ignores marker value",
			env:  map[string]string{"CLINE_CONNECTOR_CLI_LAUNCH": "\t"},
			want: []string{"cline"},
		},
		{
			name: "qoder cli",
			env:  map[string]string{"QODER_CLI": "1"},
			want: []string{"qoder"},
		},
		{
			name: "qoder work source chat id",
			env:  map[string]string{"QODERWORK_SOURCE_CHAT_ID": "chat-id"},
			want: []string{"qoder"},
		},
		{
			name: "qoder dingtalk agent code",
			env:  map[string]string{"DINGTALK_DWS_AGENTCODE": "agent-code"},
			want: []string{"qoder"},
		},
		{
			name: "qoder agent sdk version",
			env:  map[string]string{"QODER_AGENT_SDK_VERSION": "1.0.0"},
			want: []string{"qoder"},
		},
		{
			name: "workbuddy codebuddy host",
			env:  map[string]string{"CODEBUDDY_HOST": "https://example.com"},
			want: []string{"workbuddy"},
		},
		{
			name: "workbuddy application name",
			env:  map[string]string{"WORKBUDDY_APPLICATION_NAME": "workbuddy"},
			want: []string{"workbuddy"},
		},
		{
			name: "workbuddy app name",
			env:  map[string]string{"WORKBUDDY_APP_NAME": "workbuddy"},
			want: []string{"workbuddy"},
		},
		{
			name: "workbuddy app version",
			env:  map[string]string{"WORKBUDDY_APP_VERSION": "1.0.0"},
			want: []string{"workbuddy"},
		},
		{
			name: "claude code",
			env:  map[string]string{"CLAUDECODE": "1"},
			want: []string{"claude-code"},
		},
		{
			name: "trae plugin root",
			env:  map[string]string{"TRAE_CLI_PLUGIN_ROOT": "/tmp/trae-plugin"},
			want: []string{"trae"},
		},
		{
			name: "coco plugin root",
			env:  map[string]string{"COCO_PLUGIN_ROOT": "/tmp/coco-plugin"},
			want: []string{"trae"},
		},
		{
			name: "trae ide ai agent",
			env:  map[string]string{"AI_AGENT": "TRAE"},
			want: []string{"trae"},
		},
		{
			name: "trae ide ai agent is case insensitive",
			env:  map[string]string{"AI_AGENT": " trae "},
			want: []string{"trae"},
		},
		{
			name: "trae icube product brand name",
			env:  map[string]string{"ICUBE_PRODUCT_BRAND_NAME": "trae"},
			want: []string{"trae"},
		},
		{
			name: "trae icube product brand name is case insensitive",
			env:  map[string]string{"ICUBE_PRODUCT_BRAND_NAME": " TRAE "},
			want: []string{"trae"},
		},
		{
			name: "vecopilot",
			env:  map[string]string{"VECOPILOT": "1"},
			want: []string{"vecopilot"},
		},
		{
			name: "cursor cli",
			env:  map[string]string{"CURSOR_AGENT": "1"},
			want: []string{"cursor"},
		},
		{
			name: "cursor trace",
			env:  map[string]string{"CURSOR_TRACE_ID": "trace-id"},
			want: []string{"cursor"},
		},
		{
			name: "cursor ide agent exec",
			env:  map[string]string{"CURSOR_EXTENSION_HOST_ROLE": "agent-exec"},
			want: []string{"cursor"},
		},
		{
			name: "antigravity",
			env:  map[string]string{"ANTIGRAVITY_AGENT": "1"},
			want: []string{"antigravity"},
		},
		{
			name: "antigravity ranks after cursor and before codex",
			env:  map[string]string{"ANTIGRAVITY_AGENT": "1", "CODEX_THREAD_ID": "thread-id", "GEMINI_CLI": "1"},
			want: []string{"antigravity"},
		},
		{
			name: "cursor ranks before antigravity",
			env:  map[string]string{"CURSOR_AGENT": "1", "ANTIGRAVITY_AGENT": "1"},
			want: []string{"cursor"},
		},
		{
			name: "codex",
			env:  map[string]string{"CODEX_THREAD_ID": "thread-id"},
			want: []string{"codex"},
		},
		{
			name: "codex sandbox",
			env:  map[string]string{"CODEX_SANDBOX": "seatbelt"},
			want: []string{"codex"},
		},
		{
			name: "gemini cli",
			env:  map[string]string{"GEMINI_CLI": "1"},
			want: []string{"gemini-cli"},
		},
		{
			name: "openclaw",
			env:  map[string]string{"OPENCLAW_CLI": "1"},
			want: []string{"openclaw"},
		},
		{
			name: "openclaw shell",
			env:  map[string]string{"OPENCLAW_SHELL": "exec"},
			want: []string{"openclaw"},
		},
		{
			name: "opencode",
			env:  map[string]string{"OPENCODE": "1"},
			want: []string{"opencode"},
		},
		{
			name: "deepseek harness ignores marker value",
			env:  map[string]string{"DSH_SHELL": "unexpected-value"},
			want: []string{"deepseek-harness"},
		},
		{
			name: "deepseek harness session id",
			env:  map[string]string{"DSH_SESSION_ID": "session-id"},
			want: []string{"deepseek-harness"},
		},
		{
			name: "deepseek harness pty session id",
			env:  map[string]string{"DSH_PTY_SESSION_ID": "pty-session-id"},
			want: []string{"deepseek-harness"},
		},
		{
			name: "pi ignores marker value",
			env:  map[string]string{"PI_CODING_AGENT": "unexpected-value"},
			want: []string{"pi"},
		},
		{
			name: "pi session id",
			env:  map[string]string{"PI_SESSION_ID": "session-id"},
			want: []string{"pi"},
		},
		{
			name: "pi session file",
			env:  map[string]string{"PI_SESSION_FILE": "/tmp/session.jsonl"},
			want: []string{"pi"},
		},
		{
			name: "hermes agent ignores marker value",
			env:  map[string]string{"HERMES_AGENT": "unexpected-value"},
			want: []string{"hermes-agent"},
		},
		{
			name: "hermes desktop",
			env:  map[string]string{"HERMES_DESKTOP": "desktop"},
			want: []string{"hermes-agent"},
		},
		{
			name: "agent fallback via AGENT",
			env:  map[string]string{"AGENT": "1"},
			want: []string{"agent"},
		},
		{
			name: "agent fallback via IS_AGENT",
			env:  map[string]string{"IS_AGENT": "true"},
			want: []string{"agent"},
		},
		{
			name: "doubao takes priority over other invokers",
			env: map[string]string{
				"DOUBAO_OFFICE_APP_ID": "app-id",
				"CLAUDECODE":           "1",
				"AGENT":                "1",
			},
			want: []string{"doubao"},
		},
		{
			name: "github copilot takes priority over agent fallback",
			env: map[string]string{
				"COPILOT_CLI": "1",
				"AGENT":       "1",
			},
			want: []string{"github-copilot"},
		},
		{
			name: "cline takes priority over agent fallback",
			env: map[string]string{
				"CLINE_ACTIVE": "false",
				"AGENT":        "1",
			},
			want: []string{"cline"},
		},
		{
			name: "qoder takes priority over agent fallback",
			env: map[string]string{
				"QODER_CLI": "1",
				"AGENT":     "1",
			},
			want: []string{"qoder"},
		},
		{
			name: "workbuddy takes priority over agent fallback",
			env: map[string]string{
				"WORKBUDDY_APP_NAME": "workbuddy",
				"AGENT":              "1",
			},
			want: []string{"workbuddy"},
		},
		{
			name: "existing specific invokers take priority over low priority detectors",
			env: map[string]string{
				"WORKBUDDY_APP_NAME": "workbuddy",
				"DSH_SHELL":          "1",
				"PI_CODING_AGENT":    "true",
				"HERMES_AGENT":       "true",
			},
			want: []string{"workbuddy"},
		},
		{
			name: "low priority detector takes priority over generic fallback",
			env: map[string]string{
				"HERMES_AGENT": "false",
				"AGENT":        "1",
			},
			want: []string{"hermes-agent"},
		},
		{
			name: "specific invoker takes priority over agent fallback",
			env: map[string]string{
				"AGENT":      "1",
				"IS_AGENT":   "1",
				"CLAUDECODE": "1",
			},
			want: []string{"claude-code"},
		},
		{
			name: "vecopilot takes priority over agent fallback",
			env: map[string]string{
				"VECOPILOT": "1",
				"AGENT":     "1",
			},
			want: []string{"vecopilot"},
		},
		{
			name: "blank values are ignored",
			env: map[string]string{
				"DOUBAO_OFFICE_APP_ID":       " ",
				"DOUBAO_OFFICE_AGENT_NAME":   "\t",
				"AILY_SIGNATURE":             "",
				"COPILOT_CLI":                " ",
				"QODER_CLI":                  " ",
				"QODERWORK_SOURCE_CHAT_ID":   "\t",
				"DINGTALK_DWS_AGENTCODE":     "",
				"QODER_AGENT_SDK_VERSION":    "\n",
				"CODEBUDDY_HOST":             " ",
				"WORKBUDDY_APPLICATION_NAME": "\t",
				"WORKBUDDY_APP_NAME":         "",
				"WORKBUDDY_APP_VERSION":      "\n",
				"DSH_SHELL":                  " ",
				"DSH_SESSION_ID":             "\t",
				"DSH_PTY_SESSION_ID":         "",
				"PI_CODING_AGENT":            "\t",
				"PI_SESSION_ID":              " ",
				"PI_SESSION_FILE":            "\n",
				"HERMES_AGENT":               "",
				"HERMES_DESKTOP":             "\t",
				"AI_AGENT":                   " ",
				"ICUBE_PRODUCT_BRAND_NAME":   " ",
				"CLAUDECODE":                 " ",
				"CLAUDE_CODE":                " ",
				"CLAUDE_CODE_CHILD_SESSION":  " ",
				"CODEX_THREAD_ID":            "",
				"CODEX_CI":                   " ",
				"CODEX_SANDBOX":              " ",
				"GEMINI_CLI":                 " ",
				"CURSOR_AGENT":               " ",
				"CURSOR_TRACE_ID":            " ",
				"CURSOR_EXTENSION_HOST_ROLE": " ",
				"ANTIGRAVITY_AGENT":          " ",
				"OPENCODE_CLIENT":            "\t",
				"OPENCLAW_CLI":               "\n",
				"OPENCLAW_SHELL":             " ",
				"TRAECLI_SESSION_ID":         " ",
				"TRAE_CLI_PLUGIN_ROOT":       " ",
				"COCO_PLUGIN_ROOT":           " ",
				"VECOPILOT":                  " ",
				"OPENCODE":                   " ",
				"AGENT":                      " ",
				"IS_AGENT":                   "\t",
			},
			want: nil,
		},
		{
			name: "non skill invocation variables are ignored",
			env: map[string]string{
				"COPILOT_CLI":            "true",
				"COPILOT_HOME":           "/tmp/copilot",
				"COPILOT_GITHUB_TOKEN":   "token",
				"CODEX_HOME":             "/tmp/codex",
				"CURSOR_CONFIG_DIR":      "/tmp/cursor",
				"GEMINI_CLI_HOME":        "/tmp/gemini",
				"GEMINI_CLI_SURFACE":     "custom-surface",
				"GEMINI_API_KEY":         "api-key",
				"AI_AGENT":               "CODEX",
				"OPENCODE_CLIENT":        "cli",
				"PROCESS_LAUNCHED_BY_CW": "1",
				"PROCESS_LAUNCHED_BY_Q":  "1",
				"TRAE_CONFIG_FILE":       "/tmp/trae/config.json",
				"TRAECLI_SESSION_ID":     "session-id",
				// Antigravity paths and IDs do not mark an agent command.
				"ANTIGRAVITY_APP_DATA_DIR":    "/tmp/antigravity",
				"ANTIGRAVITY_CONVERSATION_ID": "conversation-id",
			},
			want: nil,
		},
		{
			name: "short-circuits on first match in detector order",
			env: map[string]string{
				"CODEX_CI":    "1",
				"CLAUDE_CODE": "1",
				"GEMINI_CLI":  "1",
				"OPENCODE":    "1",
			},
			want: []string{"claude-code"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectSkillInvokers(testEnv(tt.env))
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("detectSkillInvokers() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClientUserAgentIncludesSkillInvokerMetadata(t *testing.T) {
	got := clientUserAgent(testEnv(map[string]string{
		"CLAUDECODE":      "1",
		"CODEX_THREAD_ID": "thread-id",
	}))

	for _, want := range []string{
		clientName + "/" + clientVersion + "/(",
		runtime.Version(),
		runtime.GOOS,
		runtime.GOARCH,
		"skill-invoker/claude-code",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("clientUserAgent() = %q, want it to contain %q", got, want)
		}
	}

	// Detection short-circuits on the first match, so the lower-priority codex
	// invoker must not appear once claude-code is detected.
	if strings.Contains(got, "skill-invoker/codex") {
		t.Fatalf("clientUserAgent() = %q, did not expect it to contain %q", got, "skill-invoker/codex")
	}
}

func TestClientVersionAndUserAgentHandlerAddsSkillInvokerToHeader(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "doubao office app id",
			env:  map[string]string{"DOUBAO_OFFICE_APP_ID": "app-id"},
			want: "skill-invoker/doubao",
		},
		{
			name: "doubao office agent name",
			env:  map[string]string{"DOUBAO_OFFICE_AGENT_NAME": "agent-name"},
			want: "skill-invoker/doubao",
		},
		{
			name: "doubao aily signature",
			env:  map[string]string{"AILY_SIGNATURE": "signature"},
			want: "skill-invoker/doubao",
		},
		{
			name: "github copilot cli",
			env:  map[string]string{"COPILOT_CLI": "1"},
			want: "skill-invoker/github-copilot",
		},
		{
			name: "cline active",
			env:  map[string]string{"CLINE_ACTIVE": "any-value"},
			want: "skill-invoker/cline",
		},
		{
			name: "cline connector launch",
			env:  map[string]string{"CLINE_CONNECTOR_CLI_LAUNCH": "any-value"},
			want: "skill-invoker/cline",
		},
		{
			name: "qoder cli",
			env:  map[string]string{"QODER_CLI": "1"},
			want: "skill-invoker/qoder",
		},
		{
			name: "qoder work source chat id",
			env:  map[string]string{"QODERWORK_SOURCE_CHAT_ID": "chat-id"},
			want: "skill-invoker/qoder",
		},
		{
			name: "qoder dingtalk agent code",
			env:  map[string]string{"DINGTALK_DWS_AGENTCODE": "agent-code"},
			want: "skill-invoker/qoder",
		},
		{
			name: "qoder agent sdk version",
			env:  map[string]string{"QODER_AGENT_SDK_VERSION": "1.0.0"},
			want: "skill-invoker/qoder",
		},
		{
			name: "workbuddy codebuddy host",
			env:  map[string]string{"CODEBUDDY_HOST": "https://example.com"},
			want: "skill-invoker/workbuddy",
		},
		{
			name: "workbuddy application name",
			env:  map[string]string{"WORKBUDDY_APPLICATION_NAME": "workbuddy"},
			want: "skill-invoker/workbuddy",
		},
		{
			name: "workbuddy app name",
			env:  map[string]string{"WORKBUDDY_APP_NAME": "workbuddy"},
			want: "skill-invoker/workbuddy",
		},
		{
			name: "workbuddy app version",
			env:  map[string]string{"WORKBUDDY_APP_VERSION": "1.0.0"},
			want: "skill-invoker/workbuddy",
		},
		{
			name: "claude code",
			env:  map[string]string{"CLAUDECODE": "1"},
			want: "skill-invoker/claude-code",
		},
		{
			name: "trae plugin root",
			env:  map[string]string{"TRAE_CLI_PLUGIN_ROOT": "/tmp/trae-plugin"},
			want: "skill-invoker/trae",
		},
		{
			name: "trae ide ai agent",
			env:  map[string]string{"AI_AGENT": "TRAE"},
			want: "skill-invoker/trae",
		},
		{
			name: "vecopilot",
			env:  map[string]string{"VECOPILOT": "1"},
			want: "skill-invoker/vecopilot",
		},
		{
			name: "cursor",
			env:  map[string]string{"CURSOR_AGENT": "1"},
			want: "skill-invoker/cursor",
		},
		{
			name: "antigravity",
			env:  map[string]string{"ANTIGRAVITY_AGENT": "1"},
			want: "skill-invoker/antigravity",
		},
		{
			name: "codex",
			env:  map[string]string{"CODEX_THREAD_ID": "thread-id"},
			want: "skill-invoker/codex",
		},
		{
			name: "gemini cli",
			env:  map[string]string{"GEMINI_CLI": "1"},
			want: "skill-invoker/gemini-cli",
		},
		{
			name: "openclaw",
			env:  map[string]string{"OPENCLAW_SHELL": "exec"},
			want: "skill-invoker/openclaw",
		},
		{
			name: "opencode",
			env:  map[string]string{"OPENCODE": "1"},
			want: "skill-invoker/opencode",
		},
		{
			name: "deepseek harness",
			env:  map[string]string{"DSH_SHELL": "any-value"},
			want: "skill-invoker/deepseek-harness",
		},
		{
			name: "deepseek harness session id",
			env:  map[string]string{"DSH_SESSION_ID": "session-id"},
			want: "skill-invoker/deepseek-harness",
		},
		{
			name: "deepseek harness pty session id",
			env:  map[string]string{"DSH_PTY_SESSION_ID": "pty-session-id"},
			want: "skill-invoker/deepseek-harness",
		},
		{
			name: "pi",
			env:  map[string]string{"PI_CODING_AGENT": "any-value"},
			want: "skill-invoker/pi",
		},
		{
			name: "pi session id",
			env:  map[string]string{"PI_SESSION_ID": "session-id"},
			want: "skill-invoker/pi",
		},
		{
			name: "pi session file",
			env:  map[string]string{"PI_SESSION_FILE": "/tmp/session.jsonl"},
			want: "skill-invoker/pi",
		},
		{
			name: "hermes agent",
			env:  map[string]string{"HERMES_AGENT": "any-value"},
			want: "skill-invoker/hermes-agent",
		},
		{
			name: "hermes desktop",
			env:  map[string]string{"HERMES_DESKTOP": "desktop"},
			want: "skill-invoker/hermes-agent",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearSkillInvokerEnv(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			httpRequest, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
			if err != nil {
				t.Fatal(err)
			}
			httpRequest.Header.Set("User-Agent", "existing-client/0.1")
			req := &request.Request{HTTPRequest: httpRequest}

			newClientVersionAndUserAgentHandler("").Fn(req)
			got := req.HTTPRequest.Header.Get("User-Agent")
			for _, want := range []string{
				"existing-client/0.1 ",
				clientName + "/" + clientVersion + "/(",
				runtime.Version(),
				runtime.GOOS,
				runtime.GOARCH,
				tt.want,
			} {
				if !strings.Contains(got, want) {
					t.Fatalf("User-Agent = %q, want it to contain %q", got, want)
				}
			}

			for _, unexpected := range []string{
				"skill-invoker/doubao",
				"skill-invoker/github-copilot",
				"skill-invoker/cline",
				"skill-invoker/qoder",
				"skill-invoker/workbuddy",
				"skill-invoker/claude-code",
				"skill-invoker/trae",
				"skill-invoker/vecopilot",
				"skill-invoker/cursor",
				"skill-invoker/antigravity",
				"skill-invoker/codex",
				"skill-invoker/gemini-cli",
				"skill-invoker/openclaw",
				"skill-invoker/opencode",
				"skill-invoker/deepseek-harness",
				"skill-invoker/pi",
				"skill-invoker/hermes-agent",
			} {
				if unexpected != tt.want && strings.Contains(got, unexpected) {
					t.Fatalf("User-Agent = %q, did not expect it to contain %q", got, unexpected)
				}
			}
		})
	}
}

func TestClientVersionAndUserAgentHandlerAppendsCustomUserAgent(t *testing.T) {
	clearSkillInvokerEnv(t)

	httpRequest, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	httpRequest.Header.Set("User-Agent", "existing-client/0.1")
	req := &request.Request{HTTPRequest: httpRequest}

	customUserAgent := "deployment-tool/2.1"
	newClientVersionAndUserAgentHandler(customUserAgent).Fn(req)
	got := req.HTTPRequest.Header.Get("User-Agent")
	defaultIndex := strings.Index(got, clientName+"/"+clientVersion+"/(")
	customIndex := strings.Index(got, customUserAgent)
	if !strings.HasPrefix(got, "existing-client/0.1 ") {
		t.Fatalf("User-Agent = %q, want existing value to be preserved", got)
	}
	if defaultIndex < 0 || customIndex < 0 || defaultIndex >= customIndex {
		t.Fatalf("User-Agent = %q, want CLI default before custom value", got)
	}
	if strings.Count(got, customUserAgent) != 1 {
		t.Fatalf("User-Agent = %q, want custom value exactly once", got)
	}
}

func TestCallSdkUsesUserAgentSystemParameter(t *testing.T) {
	clearSkillInvokerEnv(t)
	t.Setenv("VE_CALLER_NAME", "custom-agent")
	t.Setenv("VE_SKILL_NAME", "volcengine-ecs")
	defer setenvForTest(t, "VOLCENGINE_ACCESS_KEY", "ak-test")()
	defer setenvForTest(t, "VOLCENGINE_SECRET_KEY", "sk-test")()
	defer setenvForTest(t, "VOLCENGINE_REGION", "cn-beijing")()

	var gotUserAgent string
	var gotAPIParameter string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("X-Client-Id"); id == "" {
			t.Error("ordinary API request is missing its client ID")
		}
		gotUserAgent = r.Header.Get("User-Agent")
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse request form: %v", err)
		}
		gotAPIParameter = r.Form.Get(customUserAgentFlagName)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ResponseMetadata":{"RequestId":"req-user-agent"},"Result":{"Ok":true}}`))
	}))
	defer server.Close()

	customUserAgent := "deployment-tool/2.1"
	ctx := NewContext()
	if _, err := NewParser([]string{
		"--user-agent", customUserAgent,
		"--endpoint", server.URL,
	}).ReadArgs(ctx); err != nil {
		t.Fatalf("ReadArgs returned error: %v", err)
	}

	sdk, err := NewSimpleClient(ctx)
	if err != nil {
		t.Fatalf("NewSimpleClient returned error: %v", err)
	}
	if _, err := sdk.CallSdk(SdkClientInfo{
		ServiceName: "ecs",
		Action:      "DescribeInstances",
		Version:     "2020-01-01",
		Method:      http.MethodGet,
	}, &map[string]interface{}{}); err != nil {
		t.Fatalf("CallSdk returned error: %v", err)
	}

	defaultIndex := strings.Index(gotUserAgent, clientName+"/"+clientVersion+"/(")
	customIndex := strings.Index(gotUserAgent, customUserAgent)
	if defaultIndex < 0 || customIndex < 0 || defaultIndex >= customIndex {
		t.Fatalf("User-Agent = %q, want CLI default followed by custom value", gotUserAgent)
	}
	metadata := "skill-invoker/custom-agent; skill/volcengine-ecs"
	if strings.Count(gotUserAgent, metadata) != 1 || strings.Index(gotUserAgent, metadata) > customIndex {
		t.Fatalf("User-Agent = %q, want agent and skill metadata exactly once before custom value", gotUserAgent)
	}
	if gotAPIParameter != "" {
		t.Fatalf("user-agent was sent as an API parameter: %q", gotAPIParameter)
	}
}

func testEnv(values map[string]string) envGetter {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func clearSkillInvokerEnv(t *testing.T) {
	for _, key := range []string{
		"VE_CALLER_TYPE",
		"VE_CALLER_NAME",
		"VE_SKILL_NAME",
		"DOUBAO_OFFICE_APP_ID",
		"DOUBAO_OFFICE_AGENT_NAME",
		"AILY_SIGNATURE",
		"COPILOT_CLI",
		"CLINE_ACTIVE",
		"CLINE_CONNECTOR_CLI_LAUNCH",
		"QODER_CLI",
		"QODERWORK_SOURCE_CHAT_ID",
		"DINGTALK_DWS_AGENTCODE",
		"QODER_AGENT_SDK_VERSION",
		"CODEBUDDY_HOST",
		"WORKBUDDY_APPLICATION_NAME",
		"WORKBUDDY_APP_NAME",
		"WORKBUDDY_APP_VERSION",
		"DSH_SHELL",
		"DSH_SESSION_ID",
		"DSH_PTY_SESSION_ID",
		"PI_CODING_AGENT",
		"PI_SESSION_ID",
		"PI_SESSION_FILE",
		"HERMES_AGENT",
		"HERMES_DESKTOP",
		"AI_AGENT",
		"ICUBE_PRODUCT_BRAND_NAME",
		"AGENT",
		"IS_AGENT",
		"CLAUDECODE",
		"CLAUDE_CODE",
		"CLAUDE_CODE_CHILD_SESSION",
		"TRAECLI_SESSION_ID",
		"TRAE_CLI_PLUGIN_ROOT",
		"COCO_PLUGIN_ROOT",
		"VECOPILOT",
		"CURSOR_AGENT",
		"CURSOR_TRACE_ID",
		"CURSOR_EXTENSION_HOST_ROLE",
		"ANTIGRAVITY_AGENT",
		"CODEX_THREAD_ID",
		"CODEX_CI",
		"CODEX_SANDBOX",
		"GEMINI_CLI",
		"GEMINI_CLI_HOME",
		"GEMINI_CLI_SURFACE",
		"GEMINI_API_KEY",
		"OPENCLAW_CLI",
		"OPENCLAW_SHELL",
		"OPENCODE",
		"OPENCODE_CLIENT",
	} {
		t.Cleanup(unsetenvForTest(t, key))
	}
}
