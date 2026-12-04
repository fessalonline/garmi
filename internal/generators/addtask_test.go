package generators

import (
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestAddTask(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"appends after the last task, keeping comments",
			"name: api # the api\ntasks:\n  build:\n    options:\n      main: ./cmd/api\n  test: {}\n# trailing\n",
			"name: api # the api\ntasks:\n  build:\n    options:\n      main: ./cmd/api\n  test: {}\n  wasm: {}\n# trailing\n"},
		{"matches the existing indentation",
			"tasks:\n    build: {}\nkind: app\n",
			"tasks:\n    build: {}\n    wasm: {}\nkind: app\n"},
		{"last task spans lines",
			"tasks:\n  build:\n    inputs: [a,\n      b]\nkind: app\n",
			"tasks:\n  build:\n    inputs: [a,\n      b]\n  wasm: {}\nkind: app\n"},
		{"no tasks key", "name: x\nkind: app", "name: x\nkind: app\ntasks:\n  wasm: {}\n"},
		{"empty flow tasks", "name: x\ntasks: {}\n", "name: x\ntasks:\n  wasm: {}\n"},
		{"null tasks", "tasks:\nname: x\n", "tasks:\n  wasm: {}\nname: x\n"},
		{"crlf", "tasks:\r\n  build: {}\r\n", "tasks:\n  build: {}\n  wasm: {}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := addTask([]byte(tt.src), "wasm")
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

func TestAddTaskExistingAndErrors(t *testing.T) {
	got, err := addTask([]byte("tasks:\n  wasm: {}\n"), "wasm")
	require.NoError(t, err)
	assert.Nil(t, got)
	got, err = addTask([]byte("tasks: {wasm: {}}\n"), "wasm")
	require.NoError(t, err)
	assert.Nil(t, got)

	_, err = addTask([]byte("tasks: {build: {}}\n"), "wasm")
	assert.ErrorContains(t, err, "line 1: add `wasm: {}` to tasks by hand")
	_, err = addTask([]byte("- a\n"), "wasm")
	assert.ErrorContains(t, err, "must be a mapping")
	_, err = addTask([]byte("tasks: [\n"), "wasm")
	assert.ErrorContains(t, err, "unclosed [")
}
