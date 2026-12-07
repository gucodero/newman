package usecase

import "example.com/features/internal/order-history/data"

type CreateOrderUseCase struct {
	Store data.Store
}

func NewCreateOrderUseCase(store data.Store) *CreateOrderUseCase {
	return &CreateOrderUseCase{Store: store}
}

type ListOrdersUseCase struct{}

func NewListOrdersUseCase() *ListOrdersUseCase { return &ListOrdersUseCase{} }
