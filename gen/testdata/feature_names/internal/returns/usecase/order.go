package usecase

import "example.com/features/internal/returns/data"

type CreateOrderUseCase struct {
	Store data.Store
}

func NewCreateOrderUseCase(store data.Store) *CreateOrderUseCase {
	return &CreateOrderUseCase{Store: store}
}
