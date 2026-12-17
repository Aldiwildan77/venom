package venom

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// isRangeFile tells if the value of a "range" attribute is the path of a data file.
func isRangeFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv", ".json":
		return true
	}
	return false
}

// loadRangeFile reads the data of a "range" attribute from a .csv or a .json file.
// A relative path is relative to the testsuite directory.
func loadRangeFile(path, workdir string) (interface{}, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(workdir, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if strings.ToLower(filepath.Ext(path)) == ".csv" {
		return readRangeCSV(f)
	}
	return readRangeJSON(f)
}

// readRangeCSV returns one map per data line, keyed by the column names of the first line.
// All the values are strings.
func readRangeCSV(r io.Reader) (interface{}, error) {
	records, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, fmt.Errorf("a CSV file needs a header line and at least one data line")
	}

	header := records[0]
	seen := make(map[string]struct{}, len(header))
	for _, column := range header {
		if column == "" {
			return nil, fmt.Errorf("the header line has an empty column name")
		}
		if _, ok := seen[column]; ok {
			return nil, fmt.Errorf("the header line has the column %q twice", column)
		}
		seen[column] = struct{}{}
	}

	rows := make([]interface{}, 0, len(records)-1)
	for _, record := range records[1:] {
		row := make(map[string]interface{}, len(header))
		for i, column := range header {
			row[column] = record[i]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// readRangeJSON returns the array or the object of a JSON file.
func readRangeJSON(r io.Reader) (interface{}, error) {
	btes, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var data interface{}
	if err := json.Unmarshal(btes, &data); err != nil {
		return nil, err
	}
	switch data.(type) {
	case []interface{}, map[string]interface{}:
		return data, nil
	}
	return nil, fmt.Errorf("a JSON file must contain an array or an object, not %T", data)
}
