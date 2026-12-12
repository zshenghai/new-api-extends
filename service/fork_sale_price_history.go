package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

func StartSalePriceHistory() {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			for range 20 {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				more, err := model.ProcessSaleHistory(ctx)
				cancel()
				if err != nil {
					common.SysError("sales price history: " + err.Error())
				}
				if err != nil || !more {
					break
				}
			}
		}
	}()
}
