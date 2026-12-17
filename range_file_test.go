package venom

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestIsRangeFile(t *testing.T) {
	assert.True(t, isRangeFile("data.csv"))
	assert.True(t, isRangeFile("dir/data.CSV"))
	assert.True(t, isRangeFile("/abs/data.json"))
	assert.False(t, isRangeFile("data.yml"))
	assert.False(t, isRangeFile(`[{"a":"b.csv"}]`))
	assert.False(t, isRangeFile("csv"))
	assert.False(t, isRangeFile(""))
}

func TestLoadRangeFileCSV(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "matrix.csv", `id,label,rules
1,"akamai, global","[{""type"":""default""}]"
2,plain,
`)

	want := []interface{}{
		map[string]interface{}{"id": "1", "label": "akamai, global", "rules": `[{"type":"default"}]`},
		map[string]interface{}{"id": "2", "label": "plain", "rules": ""},
	}

	got, err := loadRangeFile("matrix.csv", dir)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = loadRangeFile(filepath.Join(dir, "matrix.csv"), "/somewhere/else")
	require.NoError(t, err, "an absolute path ignores the workdir")
	assert.Equal(t, want, got)
}

func TestLoadRangeFileCSVErrors(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{"header only", "id,label\n", "at least one data line"},
		{"empty file", "", "at least one data line"},
		{"empty column name", "id,\n1,a\n", "empty column name"},
		{"duplicate column name", "id,id\n1,a\n", `column "id" twice`},
		{"line with a missing value", "id,label\n1\n", "wrong number of fields"},
		{"line with an extra value", "id,label\n1,a,b\n", "wrong number of fields"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeFile(t, dir, "bad.csv", tt.content)
			_, err := loadRangeFile("bad.csv", dir)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}

	_, err := loadRangeFile("missing.csv", dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no such file")
}

func TestLoadRangeFileJSON(t *testing.T) {
	dir := t.TempDir()

	// a pretty printed file ends with a newline, which "readfile" then "range: '{{.var}}'" does not support
	writeFile(t, dir, "rows.json", "[\n  {\"id\": \"1\", \"n\": 5},\n  {\"id\": \"2\", \"n\": 6}\n]\n")
	got, err := loadRangeFile("rows.json", dir)
	require.NoError(t, err)
	assert.Equal(t, []interface{}{
		map[string]interface{}{"id": "1", "n": float64(5)},
		map[string]interface{}{"id": "2", "n": float64(6)},
	}, got)

	writeFile(t, dir, "map.json", `{"foo": {"a": "b"}}`)
	got, err = loadRangeFile("map.json", dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"foo": map[string]interface{}{"a": "b"}}, got)

	writeFile(t, dir, "number.json", `5`)
	_, err = loadRangeFile("number.json", dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "array or an object")

	writeFile(t, dir, "invalid.json", `[{"id":`)
	_, err = loadRangeFile("invalid.json", dir)
	require.Error(t, err)
}

func TestParseRangedFile(t *testing.T) {
	InitTestLogger(t)
	dir := t.TempDir()
	writeFile(t, dir, "data.csv", "id,label\n1,one\n2,two\n3,three\n")
	vars := H{"venom.testsuite.workdir": dir, "datafile": "data.csv"}

	for _, raw := range []string{
		`{"type":"exec","range":"data.csv"}`,
		`{"type":"exec","range":"{{.datafile}}"}`,
	} {
		ranged, err := parseRanged(context.Background(), []byte(raw), vars)
		require.NoError(t, err, raw)
		assert.True(t, ranged.Enabled)
		require.Len(t, ranged.Items, 3, raw)
		assert.Equal(t, RangeData{Key: "0", Value: map[string]interface{}{"id": "1", "label": "one"}}, ranged.Items[0])
		assert.Equal(t, "2", ranged.Items[2].Key)
	}
}

func TestParseRangedFileError(t *testing.T) {
	InitTestLogger(t)
	vars := H{"venom.testsuite.workdir": t.TempDir()}

	_, err := parseRanged(context.Background(), []byte(`{"type":"exec","range":"missing.csv"}`), vars)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), `unable to load range file "missing.csv"`), err.Error())
}

func TestParseRangedStillRejectsOtherStrings(t *testing.T) {
	InitTestLogger(t)
	_, err := parseRanged(context.Background(), []byte(`{"type":"exec","range":"not-a-file"}`), H{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unable to parse range expression")
}

func TestRangeFileInTestsuite(t *testing.T) {
	ts, ran := runSuiteWithFiles(t, `name: range file
vars:
  datafile: matrix.csv
testcases:
  - name: from csv
    steps:
      - type: record
        range: matrix.csv
        name: "csv {{.value.id}} {{.value.rules}}"
  - name: from csv, path in a variable
    steps:
      - type: record
        range: "{{.datafile}}"
        name: "var {{.value.id}}"
  - name: from json
    steps:
      - type: record
        range: matrix.json
        name: "json {{.value.id}}"
`, false, map[string]string{
		"matrix.csv":  "id,rules\n1,\"[{\"\"type\"\":\"\"default\"\"}]\"\n2,x\n",
		"matrix.json": "[\n  {\"id\": \"a\"},\n  {\"id\": \"b\"}\n]\n",
	})

	assert.Equal(t, StatusPass, ts.Status)
	assert.Equal(t, []string{
		`csv 1 [{"type":"default"}]`, "csv 2 x",
		"var 1", "var 2",
		"json a", "json b",
	}, ran)
}
