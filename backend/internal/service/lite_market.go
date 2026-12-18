package service

import (
	"context"
	"encoding/json"
	"time"
)

type LiteMarketRead struct {
	Link      string
	Revision  int64
	ExpiresAt time.Time
	Snapshot  json.RawMessage
}

type LiteMarketStore interface {
	SaveMarketRead(context.Context, LiteMarketRead) error
	MarketReads(context.Context) ([]LiteMarketRead, error)
}
