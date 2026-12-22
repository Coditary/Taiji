package config

import (
	"strings"
	"testing"
)

func TestDefaultSystemPrompt(t *testing.T) {
	prompt := DefaultSystemPrompt()
	if strings.Contains(prompt, "<"+"think"+">") {
		t.Fatal("default prompt should not mention thinking tags")
	}
	if strings.Contains(prompt, "<|continue|>") {
		t.Fatal("default prompt should not mention continue token")
	}
	if !strings.Contains(prompt, "emit a tool call immediately") {
		t.Fatal("default prompt should require tool calls for actionable requests")
	}
	if !strings.Contains(prompt, "Continue calling tools as needed") {
		t.Fatal("default prompt should support multi-step tool loops")
	}
	if !strings.Contains(prompt, "memory_recall") {
		t.Fatal("default prompt should require lookup before claiming ignorance")
	}
}

func TestDefaultTaggedCoTSystemPrompt(t *testing.T) {
	prompt := DefaultTaggedCoTSystemPrompt()
	if !strings.Contains(prompt, "<"+"think"+">") {
		t.Fatal("prompt should contain thinking open tag")
	}
	if !strings.Contains(prompt, "</"+"think"+">") {
		t.Fatal("prompt should contain thinking close tag")
	}
	if !strings.Contains(prompt, "<|continue|>") {
		t.Fatal("prompt should describe continue token between thoughts")
	}
	if !strings.Contains(prompt, "ONE THOUGHT PER MESSAGE") {
		t.Fatal("prompt should require one thought per message")
	}
	if !strings.Contains(prompt, "### headings") {
		t.Fatal("prompt should forbid outline-style thinking")
	}
	if !strings.Contains(prompt, "nachdenken") {
		t.Fatal("prompt should mention explicit thinking requests")
	}
	if !strings.Contains(prompt, "Turn 1") {
		t.Fatal("prompt should demonstrate multi-turn chain example")
	}
}

func TestDefaultSystemPromptSectionsMatchDefault(t *testing.T) {
	sections := DefaultSystemPromptSections()
	if sections.Intro == "" || sections.Rules == "" || sections.ToolCalling == "" ||
		sections.Tools == "" || sections.Workflow == "" || sections.Examples == "" {
		t.Fatalf("all default sections must be non-empty: %#v", sections)
	}
	if !strings.HasPrefix(sections.Rules, "## Rules\n") {
		t.Fatalf("unexpected Rules section header: %q", sections.Rules)
	}
	if !strings.HasPrefix(sections.ToolCalling, "## Tool calling\n") {
		t.Fatalf("unexpected ToolCalling section header: %q", sections.ToolCalling)
	}
	if !strings.HasPrefix(sections.Tools, "## Tools\n") {
		t.Fatalf("unexpected Tools section header: %q", sections.Tools)
	}
	if !strings.HasPrefix(sections.Workflow, "## Workflow\n") {
		t.Fatalf("unexpected Workflow section header: %q", sections.Workflow)
	}
	if !strings.HasPrefix(sections.Examples, "## Examples\n") {
		t.Fatalf("unexpected Examples section header: %q", sections.Examples)
	}
	if got, want := sections.Build(), DefaultSystemPrompt(); got != want {
		t.Fatalf("DefaultSystemPromptSections().Build() != DefaultSystemPrompt()\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestSystemPromptSectionsSwapAndOmit(t *testing.T) {
	base := DefaultSystemPromptSections()

	swapped := base.WithToolCalling("## Tool calling\nCustom tool calling instructions.")
	prompt := swapped.Build()
	if !strings.Contains(prompt, "Custom tool calling instructions.") {
		t.Fatalf("swapped ToolCalling missing from built prompt:\n%s", prompt)
	}
	if strings.Contains(prompt, "native structured tool_calls API") {
		t.Fatalf("original ToolCalling leaked into swapped prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "## Rules\n") || !strings.Contains(prompt, "## Tools\n") {
		t.Fatalf("other sections should remain intact:\n%s", prompt)
	}
	// Original struct must not be mutated.
	if !strings.Contains(base.ToolCalling, "native structured tool_calls API") {
		t.Fatal("WithToolCalling must not mutate original sections")
	}

	omitted := base
	omitted.Examples = "   "
	omittedPrompt := omitted.Build()
	if strings.Contains(omittedPrompt, "## Examples") {
		t.Fatalf("blank Examples section should be omitted:\n%s", omittedPrompt)
	}
	if strings.Contains(omittedPrompt, "\n\n\n") {
		t.Fatalf("omitting a section must not leave triple newlines:\n%s", omittedPrompt)
	}
}

func TestDefaultTaggedCoTPromptSectionsMatchDefault(t *testing.T) {
	sections := DefaultTaggedCoTPromptSections()
	if sections.Intro == "" || sections.Step0 == "" || sections.ChainedReasoning == "" ||
		sections.Rules == "" || sections.ExampleTrivial == "" || sections.ExampleChain == "" ||
		sections.Reminder == "" {
		t.Fatalf("all default CoT sections must be non-empty: %#v", sections)
	}
	if !strings.HasPrefix(sections.Step0, "# STEP 0") {
		t.Fatalf("unexpected Step0 section header: %q", sections.Step0)
	}
	if !strings.HasPrefix(sections.ChainedReasoning, "# CHAINED REASONING") {
		t.Fatalf("unexpected ChainedReasoning section header: %q", sections.ChainedReasoning)
	}
	if !strings.HasPrefix(sections.Rules, "Rules:\n") {
		t.Fatalf("unexpected Rules section header: %q", sections.Rules)
	}
	if !strings.HasPrefix(sections.ExampleTrivial, "# EXAMPLE — trivial") {
		t.Fatalf("unexpected ExampleTrivial section header: %q", sections.ExampleTrivial)
	}
	if !strings.HasPrefix(sections.ExampleChain, "# EXAMPLE — chain") {
		t.Fatalf("unexpected ExampleChain section header: %q", sections.ExampleChain)
	}
	if got, want := sections.Build(), DefaultTaggedCoTSystemPrompt(); got != want {
		t.Fatalf("DefaultTaggedCoTPromptSections().Build() != DefaultTaggedCoTSystemPrompt()\ngot:\n%s\nwant:\n%s", got, want)
	}

	omitted := sections
	omitted.ExampleTrivial = ""
	if got := omitted.Build(); strings.Contains(got, "# EXAMPLE — trivial") || strings.Contains(got, "\n\n\n") {
		t.Fatalf("omitting ExampleTrivial failed:\n%s", got)
	}
}
