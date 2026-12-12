package depgraph

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/dominikbraun/graph"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/analysis"
)

// dotEscape escapes text for a quoted string of DOT. Types need it: the tag
// of a field of a struct has quotes and backslashes.
var dotEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// vertexAttrs returns how a module is drawn. The label is ready for a quoted
// string of DOT: its texts are escaped and \n separates its lines.
func vertexAttrs(p *analysis.Provider) []func(*graph.VertexProperties) {
	var label string
	shape, style := "box", ""
	key := dotEscape.Replace(p.KeyString())
	switch p.Kind() {
	case analysis.KindInput:
		label = fmt.Sprintf(`%s\nparameter %s of %s`, key, p.InputLabel(), p.Name())
		shape = "oval"
	case analysis.KindCollection:
		label = fmt.Sprintf(`%s\nevery module of %s`, key, dotEscape.Replace(analysis.TypeString(p.Elem)))
		shape = "box3d"
	case analysis.KindBound:
		label = fmt.Sprintf(`%s\n//newman:bind on %s (%s)`, key, p.Name(), p.Scope)
	default:
		label = fmt.Sprintf(`%s\n%s (%s)`, key, p.Name(), p.Scope)
	}
	if shape == "box" {
		style = map[newman.Scope]string{newman.ScopeSingleton: "bold", newman.ScopeScoped: "rounded"}[p.Scope]
		if style == "" {
			style = "dashed"
		}
	}
	attrs := []func(*graph.VertexProperties){
		graph.VertexAttribute("label", label),
		graph.VertexAttribute("shape", shape),
	}
	if style != "" {
		attrs = append(attrs, graph.VertexAttribute("style", style))
	}
	return attrs
}

// WriteDOT writes the graph in Graphviz DOT format: the modules in the
// order of the program and then the dependencies, so the output only changes
// with the graph. Singletons are drawn with bold boxes, factories with dashed
// boxes, scoped modules with rounded boxes, collections with 3D boxes, the
// values of NewmanScope with ovals and NewmanApplication with a double
// octagon; a dependency through a provider is a dashed edge and that of a
// //newman:bind, a dotted one.
func (g *Graph) WriteDOT(w io.Writer) error {
	adjacency, err := g.dag.AdjacencyMap()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	out.WriteString("strict digraph {\n\trankdir=\"LR\";\n\n")
	ids := slices.Sorted(maps.Keys(adjacency))
	for _, id := range ids {
		_, props, err := g.dag.VertexWithProperties(id)
		if err != nil {
			return err
		}
		if id >= 0 && id < len(g.vertices) {
			// Drawn now, after Build inferred the lifetime of auto modules.
			props = graph.VertexProperties{Attributes: make(map[string]string)}
			for _, attr := range vertexAttrs(g.vertices[id]) {
				attr(&props)
			}
		}
		fmt.Fprintf(&out, "\t\"%d\"%s;\n", id, dotAttrs(props.Attributes))
	}
	out.WriteString("\n")
	for _, from := range ids {
		for _, to := range slices.Sorted(maps.Keys(adjacency[from])) {
			fmt.Fprintf(&out, "\t\"%d\" -> \"%d\"%s;\n", from, to, dotAttrs(adjacency[from][to].Properties.Attributes))
		}
	}
	out.WriteString("}\n")
	_, err = w.Write(out.Bytes())
	return err
}

// dotAttrs spells the attributes of a vertex or an edge, sorted by name. The
// values are already escaped; see vertexAttrs.
func dotAttrs(attrs map[string]string) string {
	if len(attrs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(attrs))
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, k, attrs[k]))
	}
	return " [ " + strings.Join(parts, ", ") + " ]"
}
