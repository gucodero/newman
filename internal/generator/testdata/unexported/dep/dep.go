package dep

type hidden struct{}

type Visible struct{}

func newVisibleSingleton() *Visible { return &Visible{} }

func NewHiddenFactory() *hidden { return &hidden{} }

var _ = newVisibleSingleton
