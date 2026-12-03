package application

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"mpcm/internal/output"
)

// BenchmarkContextOutput 使用统一 UTF-8 字节口径，不代表真实模型计费。
func BenchmarkContextOutput(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	var project strings.Builder
	project.WriteString("schemaVersion: 1\nid: bench\nname: Bench\nobjective: measured\ntechnology: {language: Go}\nconstraints: [mandatory-constraint]\niterations:\n")
	for m := 0; m < 20; m++ {
		fmt.Fprintf(&project, "  - id: M%02d\n    name: Module%02d\n    dependencies: []\n", m, m)
	}
	importStart := time.Now()
	if _, err := Init(ctx, root, []byte(project.String())); err != nil {
		b.Fatal(err)
	}
	fullBytes := len(project.String())
	moduleBytes := 0
	moduleTotal := 0
	for m := 0; m < 20; m++ {
		module := fmt.Sprintf("M%02d", m)
		var design strings.Builder
		for s := 0; s < 3; s++ {
			fmt.Fprintf(&design, "## Section %d\n<!-- pcm:section=s%d -->\n%s\n", s, s, strings.Repeat("document content and design rules ", 45))
		}
		var tasks strings.Builder
		fmt.Fprintf(&tasks, "schemaVersion: 1\niterationId: %s\ntasks:\n", module)
		for n := 0; n < 15; n++ {
			fmt.Fprintf(&tasks, "  - id: T%02d-%02d\n    title: task\n    description: implementation\n    designRefs:\n      - iteration: %s\n        section: s%d\n    acceptanceCriteria: [verified]\n", m, n, module, n%3)
		}
		if err := ImportModule(ctx, root, module, []byte(design.String()), []byte(tasks.String())); err != nil {
			b.Fatal(err)
		}
		fullBytes += len(design.String()) + len(tasks.String())
		size := len(project.String()) + len(design.String()) + len(tasks.String())
		moduleTotal += size * 15
		if m == 0 {
			moduleBytes = size
		}
	}
	importDuration := time.Since(importStart)
	result, err := BuildContext(ctx, root, "T00-00", 100000)
	if err != nil {
		b.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(result.Project["constraints"]), "mandatory-constraint") {
		b.Fatal("missing required constraint")
	}
	var out bytes.Buffer
	if err = output.Write(&out, output.Response{OK: true, Data: result}); err != nil {
		b.Fatal(err)
	}
	contextTotal := 0
	for m := 0; m < 20; m++ {
		for n := 0; n < 15; n++ {
			item, e := BuildContext(ctx, root, fmt.Sprintf("T%02d-%02d", m, n), 100000)
			if e != nil {
				b.Fatal(e)
			}
			if len(item.Sections) != 1 || item.Sections[0].Content == "" || len(item.Task.AcceptanceCriteria) != 1 {
				b.Fatal("missing required task context")
			}
			if !strings.Contains(fmt.Sprint(item.Project["constraints"]), "mandatory-constraint") {
				b.Fatal("missing required constraint")
			}
			var encoded bytes.Buffer
			if e = output.Write(&encoded, output.Response{OK: true, Data: item}); e != nil {
				b.Fatal(e)
			}
			contextTotal += encoded.Len()
		}
	}
	contextBytes := out.Len()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err = BuildContext(ctx, root, "T00-00", 100000); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(fullBytes), "baseline-bytes/op")
	b.ReportMetric(float64(moduleBytes), "module-bytes/op")
	b.ReportMetric(float64(contextBytes), "context-bytes/op")
	b.ReportMetric(float64(fullBytes*300), "baseline-cumulative-bytes")
	b.ReportMetric(float64(moduleTotal), "module-cumulative-bytes")
	b.ReportMetric(float64(contextTotal), "context-cumulative-bytes")
	b.ReportMetric(0, "missing-constraints")
	b.ReportMetric(float64(fullBytes), "import-source-bytes")
	b.ReportMetric(float64(importDuration.Nanoseconds()), "import-ns")
}
