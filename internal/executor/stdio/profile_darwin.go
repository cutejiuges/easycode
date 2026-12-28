package stdio

import (
	"path/filepath"
	"strconv"
	"strings"

	"easycode/internal/extension/localfile"
)

func sandboxProfile(p Program, preparation *Preparation) (string, error) {
	execPaths := []string{p.Path}
	files := append([]string{"/dev/null", "/dev/urandom", p.Directory}, p.Files...)
	trees := append([]string{"/usr/lib", "/System/Library"}, p.Trees...)
	var extra string
	if preparation != nil {
		execPaths = append(execPaths, preparation.Interpreters...)
		if len(preparation.Interpreters) > 0 {
			extra += "(allow process-fork)(allow signal (target same-sandbox))"
		}
		tmp := localfile.SystemPath(preparation.Temporary)
		if !absolute(tmp) || !strings.HasPrefix(p.Directory, tmp+"/") {
			return "", errStart
		}
		extra += "(allow file-write* (subpath " + strconv.Quote(tmp) + ") (literal \"/dev/null\"))"
		trees = append(trees, tmp)
	}
	if p.Documents != "" {
		if !absolute(p.Documents) || !strings.HasPrefix(p.Documents, p.Directory+"/") {
			return "", errStart
		}
		relative := "/view" + strings.TrimPrefix(p.Documents, p.Directory)
		extra += "(allow file-read* (require-all (subpath " + strconv.Quote(p.Documents) + ") (mount-relative-subpath " + strconv.Quote(relative) + ")))"
	}
	files = append(files, execPaths...)
	var reads, metadata, execute strings.Builder
	for _, list := range []struct {
		op    string
		paths []string
	}{{"literal", files}, {"subpath", trees}} {
		for _, path := range list.paths {
			if !absolute(path) {
				return "", errStart
			}
			q := strconv.Quote(path)
			reads.WriteString(" (" + list.op + " " + q + ")")
			metadata.WriteString(" (path-ancestors " + q + ")")
		}
	}
	for _, path := range execPaths {
		execute.WriteString(" (literal " + strconv.Quote(path) + ")")
	}
	return "(version 1)(deny default)(allow sysctl-read)(allow file-read-data (literal \"/\"))" +
		"(allow process-exec" + execute.String() + ")(allow file-read-metadata" + metadata.String() + ")" +
		"(allow file-read*" + reads.String() + ")" + extra, nil
}

func absolute(path string) bool {
	return path != "/" && filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "\x00\r\n")
}
