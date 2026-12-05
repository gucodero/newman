package newman

type Engine struct{}

func NewEngineFactory() *Engine { return &Engine{} }
