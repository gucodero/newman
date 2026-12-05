package depgraph

import (
	"fmt"
	"io"
	"strings"

	"github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/analysis"
)

func vertexAttrs(p *analysis.Provider) []func(*graph.VertexProperties) {
	var label string
	shape, style := "box", ""
	switch p.Kind() {
	case analysis.KindInput:
		label = fmt.Sprintf(`%s\nparameter %s of %s`, p.KeyString(), p.Input.Name(), p.Name())
		shape = "oval"
	case analysis.KindCollection:
		label = fmt.Sprintf(`%s\nevery module of %s`, p.KeyString(), analysis.TypeString(p.Elem))
		shape = "box3d"
	case analysis.KindBound:
		label = fmt.Sprintf(`%s\n//newman:bind on %s (%s)`, p.KeyString(), p.Name(), p.Scope)
	default:
		label = fmt.Sprintf(`%s\n%s (%s)`, p.KeyString(), p.Name(), p.Scope)
	}
	if shape == "box" {
		style = map[newman.Scope]string{newman.ScopeSingleton: "bold", newman.ScopeScoped: "rounded"}[p.Scope]
		if style == "" {
			style = "dashed"
		}
	}
	attrs := []func(*graph.VertexProperties){
		graph.VertexAttribute("label", strings.ReplaceAll(label, `"`, `\"`)),
		graph.VertexAttribute("shape", shape),
	}
	if style != "" {
		attrs = append(attrs, graph.VertexAttribute("style", style))
	}
	return attrs
}

// WriteDOT writes the graph in Graphviz DOT format. Singletons are drawn with
// bold boxes, factories with dashed boxes, scoped modules with rounded boxes,
// collections with 3D boxes and the values of NewmanScope with ovals.
func (g *Graph) WriteDOT(w io.Writer) error {
	return draw.DOT(g.dag, w, draw.GraphAttribute("rankdir", "LR"))
}
