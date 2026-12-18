package display

import (
	"testing"
)

func TestHeaderDoesNotPanic(t *testing.T) {
	Header()
}

func TestPromptDoesNotPanic(t *testing.T) {
	Prompt("test prompt")
}

func TestError(t *testing.T) {
	Error("something went wrong")
}
