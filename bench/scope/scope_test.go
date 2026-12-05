package scope

import (
	"context"
	"testing"
)

var sink *Handler

func TestScopeSharesTx(t *testing.T) {
	s := newmanBeginScope(context.Background(), 7)
	h, err := s.handlerFactory()
	if err != nil {
		t.Fatal(err)
	}
	if h.Users.tx != h.Orders.tx || h.ID != 7 {
		t.Fatalf("handler = %+v", h)
	}
	if err := s.End(nil); err != nil || !h.Users.tx.done {
		t.Fatalf("End = %v, done = %v", err, h.Users.tx.done)
	}
}

// request is one request with the generated scope.
func request(ctx context.Context, id RequestID) {
	s := newmanBeginScope(ctx, id)
	h, err := s.handlerFactory()
	sink = h
	_ = s.End(err)
}

// handwritten is the same request wired by hand.
func handwritten(db *DB, ctx context.Context, id RequestID) {
	tx, err := NewTxScoped(ctx, db)
	if err != nil {
		return
	}
	sink = NewHandlerFactory(NewUserRepositoryFactory(tx), NewOrderRepositoryFactory(tx, db), id)
	_ = tx.Close(nil)
}

// BenchmarkScopeRequest begins a scope, resolves the handler and ends the
// scope, as an HTTP middleware would per request.
func BenchmarkScopeRequest(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		request(ctx, RequestID(i))
	}
}

// BenchmarkScopeHandwritten is BenchmarkScopeRequest wired by hand.
func BenchmarkScopeHandwritten(b *testing.B) {
	ctx := context.Background()
	db := NewDBSingleton()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		handwritten(db, ctx, RequestID(i))
	}
}

func BenchmarkScopeRequestParallel(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			request(ctx, 1)
		}
	})
}
