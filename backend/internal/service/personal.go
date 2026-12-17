package service

import "context"

type PersonalRepository interface {
	ProcurementPrices
	Key(ctx context.Context, ownerID int64) (string, error)
	ReplaceKey(ctx context.Context, ownerID int64, old, next string) (bool, error)
	Proxy(ctx context.Context) (string, int, error)
	SaveProxy(ctx context.Context, host string, port int) error
}
