package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
)

const baselinePath = "tools/commentbody/baseline.json"

var baselinePaths = []string{baselinePath, "frontend/comment-body-baseline.json"}

func main() {
	update := flag.Bool("update", false, "rewrite the baseline to the current counts")
	against := flag.String("against", "", "git ref: fail if a baseline gained a file or a higher count than at that ref")
	flag.Parse()
	if *against != "" {
		if err := checkAgainst(*against); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(".", *update); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, update bool) error {
	found, err := scanTree(root)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for file, list := range found {
		counts[file] = len(list)
	}
	if update {
		return writeBaseline(root+"/"+baselinePath, counts)
	}
	baseline, err := readBaseline(root + "/" + baselinePath)
	if err != nil {
		return err
	}
	for _, note := range improvements(counts, baseline) {
		fmt.Fprintln(os.Stderr, note)
	}
	problems := compare(counts, baseline, found)
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, p)
		}
		return fmt.Errorf("commentbody: %d file(s) off baseline", len(problems))
	}
	return nil
}

func compare(counts, baseline map[string]int, found map[string][]finding) []string {
	var problems []string
	for _, file := range sortedKeys(counts) {
		if counts[file] > baseline[file] {
			problems = append(problems, fmt.Sprintf("%s: %d findings, baseline allows %d", file, counts[file], baseline[file]))
			for _, f := range found[file] {
				problems = append(problems, fmt.Sprintf("  %s: %s", f.pos, f.kind))
			}
		}
	}
	return problems
}

func improvements(counts, baseline map[string]int) []string {
	var notes []string
	for _, file := range sortedKeys(baseline) {
		if counts[file] < baseline[file] {
			notes = append(notes, fmt.Sprintf(
				"note: %s has %d findings, baseline says %d; `just comment-body-update` locks in the gain",
				file, counts[file], baseline[file]))
		}
	}
	return notes
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func readBaseline(path string) (map[string]int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeCounts(data)
}

func decodeCounts(data []byte) (map[string]int, error) {
	counts := map[string]int{}
	return counts, json.Unmarshal(data, &counts)
}

func writeBaseline(path string, counts map[string]int) error {
	data, err := json.MarshalIndent(counts, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func checkAgainst(ref string) error {
	var problems []string
	for _, path := range baselinePaths {
		if introducedBy(ref, path) || absent(path) {
			continue
		}
		found, err := growthAgainst(ref, path)
		if err != nil {
			return err
		}
		problems = append(problems, found...)
	}
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("commentbody: baseline grew against %s; remove the comments instead of raising the count", ref)
	}
	return nil
}

// absent reports whether path does not exist in the working tree. A repository
// without that half (rela has no frontend/) has no baseline there to grow.
func absent(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func growthAgainst(ref, path string) ([]string, error) {
	out, err := exec.CommandContext(context.Background(), "git", "show", ref+":"+path).Output()
	if err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w", ref, path, err)
	}
	old, err := decodeCounts(out)
	if err != nil {
		return nil, err
	}
	current, err := readBaseline(path)
	if err != nil {
		return nil, err
	}
	renames, err := renamedSince(ref)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, p := range grew(followRenames(old, renames), current) {
		problems = append(problems, path+": "+p)
	}
	return problems, nil
}

// renamedSince maps each file git sees as renamed between ref and the working
// tree to its old path.
func renamedSince(ref string) (map[string]string, error) {
	out, err := exec.CommandContext(context.Background(), "git", "diff", "--find-renames", "--name-status",
		"--diff-filter=R", ref).Output()
	if err != nil {
		return nil, fmt.Errorf("git diff --find-renames %s: %w", ref, err)
	}
	return parseRenames(string(out)), nil
}

// parseRenames reads `git diff --name-status` lines of the form
// "R<score>\told\tnew" into a new-to-old map.
func parseRenames(out string) map[string]string {
	renames := map[string]string{}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) == 3 && strings.HasPrefix(fields[0], "R") {
			renames[fields[2]] = fields[1]
		}
	}
	return renames
}

// followRenames returns old with each renamed file's count also under its
// new path, so moving a file is not read as a new baseline entry.
func followRenames(old map[string]int, renames map[string]string) map[string]int {
	out := make(map[string]int, len(old))
	maps.Copy(out, old)
	for newPath, oldPath := range renames {
		if n, ok := old[oldPath]; ok {
			if _, exists := out[newPath]; !exists {
				out[newPath] = n
			}
		}
	}
	return out
}

func introducedBy(ref, path string) bool {
	return exec.CommandContext(context.Background(), "git", "cat-file", "-e", ref+":"+path).Run() != nil
}

func grew(old, current map[string]int) []string {
	var problems []string
	for _, file := range sortedKeys(current) {
		before, known := old[file]
		if !known || current[file] > before {
			problems = append(problems, fmt.Sprintf("%s: baseline %d, was %d", file, current[file], before))
		}
	}
	return problems
}
