package mcp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"net/mail"
	"path"
	"regexp"
	"slices"
	"strings"

	"easycode/internal/codec"
)

type wheelFile struct {
	Filename string `json:"filename"`
	Python   string `json:"requires-python"`
	URL      string `json:"url"`
	Hashes   struct {
		SHA256 string `json:"sha256"`
	} `json:"hashes"`
	Yanked json.RawMessage `json:"yanked,omitempty"`
}

type wheel struct {
	distribution
	file   string
	files  archiveFiles
	entry  string
	record []byte
}

type wheelSolver struct {
	python  pythonRuntime
	wheels  map[string]*wheel
	indexes map[string]map[string]wheelFile
}

func (w *wheelSolver) index(ctx context.Context, p *preparation, q wheelQuery) ([]wheelQuery, error) {
	files, ok := w.indexes[q.Name]
	if !ok {
		data, err := p.registry.metadata(ctx, q.Name)
		if err != nil {
			return nil, err
		}
		var index struct {
			Name  string      `json:"name"`
			Files []wheelFile `json:"files"`
		}
		if codec.ValidateBoundedJSON(data, 16<<20, 32, false) != nil || codec.UnmarshalExactFields(data, &index) != nil || normalizeDistribution(index.Name) != q.Name {
			return nil, BadPackage
		}
		files = make(map[string]wheelFile)
		for _, f := range index.Files {
			if len(f.Yanked) > 0 && string(f.Yanked) != "false" || !allowedArtifact(wheelPackage, q.Name, f.URL) || !safeSegment(f.Filename, dependencies) || path.Base(f.URL) != f.Filename || !strings.HasSuffix(f.Filename, ".whl") {
				continue
			}
			if _, ok := files[f.Filename]; ok {
				return nil, BadPackage
			}
			hash, e := hex.DecodeString(f.Hashes.SHA256)
			if e != nil || len(hash) != sha256.Size {
				return nil, Integrity
			}
			files[f.Filename] = f
		}
		if len(files) == 0 {
			return nil, BadPackage
		}
		w.indexes[q.Name] = files
	}
	input := wheelInput{Mode: "index", Name: q.Name, Constraint: q.Constraint}
	for _, f := range files {
		input.Files = append(input.Files, f)
	}
	return w.filter(ctx, p, input)
}

func (w *wheelSolver) collect(ctx context.Context, p *preparation) error {
	top := wheelQuery{Name: p.form.distribution}
	if v := p.form.version; v != "" && v != "latest" {
		top.Constraint = "==" + v
	}
	queue := []wheelQuery{top}
	seen := map[wheelQuery]bool{top: true}
	for len(queue) > 0 {
		q := queue[0]
		queue = queue[1:]
		options, err := w.index(ctx, p, q)
		if err != nil {
			return err
		}
		if len(options) == 0 || len(options) > 3 {
			return BadPackage
		}
		for _, choice := range options {
			f, ok := w.indexes[q.Name][choice.Name]
			if !ok || !pythonVersion(choice.Constraint) {
				return BadPackage
			}
			if _, ok = w.wheels[f.Filename]; ok {
				continue
			}
			if len(w.wheels) >= maxDistributions {
				return PackageLimit
			}
			data, e := p.registry.artifact(ctx, q.Name, f.URL)
			if e != nil {
				return e
			}
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != f.Hashes.SHA256 {
				return Integrity
			}
			candidate := &wheel{file: f.Filename, distribution: distribution{Name: q.Name, Version: choice.Constraint, Digest: f.Hashes.SHA256}}
			input, e := candidate.inspect(ctx, p, data)
			if e != nil {
				return e
			}
			reqs, e := w.filter(ctx, p, input)
			if e != nil {
				return e
			}
			for _, dep := range reqs {
				if !pythonName(dep.Name) || len(dep.Constraint) > 512 {
					return BadPackage
				}
				dep.Name = normalizeDistribution(dep.Name)
				if err = p.registry.register(dep.Name); err != nil {
					return err
				}
				candidate.Requires = append(candidate.Requires, dep.Name)
				if !seen[dep] {
					if len(seen) >= maxDistributions {
						return PackageLimit
					}
					seen[dep] = true
					queue = append(queue, dep)
				}
			}
			slices.Sort(candidate.Requires)
			candidate.Requires = slices.Compact(candidate.Requires)
			if err = writePrivate(p.private+"/downloads/"+f.Filename, data); err != nil {
				return err
			}
			w.wheels[f.Filename] = candidate
		}
	}
	return nil
}

func (c *wheel) inspect(ctx context.Context, p *preparation, raw []byte) (wheelInput, error) {
	var input wheelInput
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) > 32768 {
		return input, BadPackage
	}
	name, tail, _ := strings.Cut(c.file, "-")
	version, _, _ := strings.Cut(tail, "-")
	if normalizeDistribution(name) != c.Name || version != c.Version {
		return input, Integrity
	}
	c.Location = name + "-" + version + ".dist-info"
	for _, f := range z.File {
		dir := f.Mode().IsDir()
		if !dir && !f.Mode().IsRegular() || strings.Contains(f.Name, ".data/") || strings.HasPrefix(f.Name, "bin/") {
			return input, BadPackage
		}
		rel, info := strings.CutPrefix(f.Name, c.Location+"/")
		if !info && strings.Contains(f.Name, ".dist-info/") {
			return input, Integrity
		}
		reader, err := f.Open()
		if err != nil {
			return input, Integrity
		}
		keep := info && (rel == "METADATA" || rel == "RECORD" || rel == "entry_points.txt")
		data, err := p.budget.add(ctx, &c.files, f.Name, dir, reader, keep)
		reader.Close()
		if err != nil {
			return input, err
		}
		if !keep {
			continue
		}
		switch rel {
		case "METADATA":
			msg, e := mail.ReadMessage(bytes.NewReader(data))
			if e != nil || normalizeDistribution(msg.Header.Get("Name")) != c.Name || msg.Header.Get("Version") != c.Version {
				return input, Integrity
			}
			input = wheelInput{Mode: "requirements", Name: c.Name, Constraint: msg.Header.Get("Requires-Python"), Requires: msg.Header["Requires-Dist"]}
		case "RECORD":
			c.record = data
		case "entry_points.txt":
			if c.Name == p.form.distribution {
				c.entry, err = consoleScript(data, p.form.entry)
				if err != nil {
					return input, err
				}
			}
		}
	}
	if input.Mode == "" || !c.validRecord() {
		return input, Integrity
	}
	return input, nil
}

func (c *wheel) validRecord() bool {
	r := csv.NewReader(bytes.NewReader(c.record))
	r.FieldsPerRecord = 3
	rows, err := r.ReadAll()
	if err != nil || len(rows) != len(c.files.hashes) {
		return false
	}
	seen := make(map[string]bool)
	for _, row := range rows {
		hash, ok := c.files.hashes[row[0]]
		if !ok || seen[row[0]] {
			return false
		}
		seen[row[0]] = true
		if row[0] == c.Location+"/RECORD" {
			if row[1] != "" || row[2] != "" {
				return false
			}
		} else if row[1] != "sha256="+base64.RawURLEncoding.EncodeToString(hash[:]) {
			return false
		}
	}
	return true
}

func consoleScript(data []byte, command string) (string, error) {
	var entry string
	active := false
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			active = line == "[console_scripts]"
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !active || !ok || strings.TrimSpace(key) != command {
			continue
		}
		if entry != "" {
			return "", BadPackage
		}
		entry = strings.TrimSpace(value)
		valid, _ := regexp.MatchString(`^[A-Za-z_]\w*(\.[A-Za-z_]\w*)*:[A-Za-z_]\w*(\.[A-Za-z_]\w*)*$`, entry)
		if !valid {
			return "", BadPackage
		}
	}
	if entry == "" {
		return "", BadPackage
	}
	return entry, nil
}
