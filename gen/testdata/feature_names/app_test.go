package features

import (
	"testing"

	ordersData "example.com/features/internal/order-history/data"
	ordersSource "example.com/features/internal/order-history/data/datasource"
	orders "example.com/features/internal/order-history/usecase"
	returnsData "example.com/features/internal/returns/data"
	returnsSource "example.com/features/internal/returns/data/datasource"
	returns "example.com/features/internal/returns/usecase"
	shared "example.com/features/shared/usecase"
)

func TestFeatureReplacements(t *testing.T) {
	r := newmanReplace(t)
	r.OrderHistoryCreateOrderUseCase(&orders.CreateOrderUseCase{})
	r.ReturnsCreateOrderUseCase(&returns.CreateOrderUseCase{})
	r.OrderHistoryRepositorySingleton(&ordersData.Repository{})
	r.ReturnsRepositorySingleton(&returnsData.Repository{})
	r.OrderHistoryRepositorySingletonAsStore(&ordersData.Repository{})
	r.ReturnsRepositorySingletonAsStore(&returnsData.Repository{})
	r.OrderHistorySourceSingleton2(&ordersSource.Source{})
	r.ReturnsSourceSingleton(&returnsSource.Source{})

	r.OrderHistoryFooSingleton(&orders.Foo{})
	// The shared module keeps the suffix assigned by v0.7.0.
	r.UsecaseFooSingleton2(&shared.Foo{})

	r.ListOrdersUseCase(&orders.ListOrdersUseCase{})
	r.OrderHistorySourceSingleton(&ReservedSource{})
}
