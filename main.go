package main

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/smartcontractkit/chainlink-common/pkg/logger"

	"github.com/smartcontractkit/chainlink-evm/pkg/config/chaintype"
	"github.com/smartcontractkit/chainlink-evm/pkg/gas"

	"github.com/smartcontractkit/chainlink-evm/pkg/txm/clientwrappers"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/storage"

	"github.com/dimriou/txmv2test/config"
)

func main() {
	// Setup 1: Current Arbitrum defaults (Legacy / SuggestedPrice)
	simpleEthArb("legacy-default", false, 0)
	// Setup 2: New Arbitrum defaults (EIP-1559 / FeeHistory priority fee auction)
	simpleEthArb("eip1559-fee-history", true, 10)
	//hederaTest()
	//MultiOFA()
	//simpleEth()
}

func initGasEstimator(lggr logger.Logger, client *clientwrappers.GethClient, chainID *big.Int, gasConfig config.GasEstimator, chainType chaintype.ChainType) (gas.EvmFeeEstimator, error) {
	estimator, err := gas.NewEstimator(lggr, client, chainType, chainID, gasConfig, nil)
	if err != nil {
		lggr.Fatal("Couldn't create estimator!", err)
		return nil, err
	}
	err = estimator.Start(context.TODO())
	if err != nil {
		lggr.Fatal("Couldn't start estimator!", err)
		return nil, err
	}
	// Committing a synchronization sin for the purposes of this test to make sure the estimator has up-to-date prices.
	time.Sleep(3 * time.Second)
	return estimator, nil
}

func initFeeHistoryEstimator(lggr logger.Logger, client *clientwrappers.GethClient, chainID *big.Int, feeHistoryEstimatorConfig gas.FeeHistoryEstimatorConfig, gasEstimationConfig gas.LimitEstimationConfig) (gas.EvmFeeEstimator, error) {
	fh := gas.NewFeeHistoryEstimator(lggr, client, feeHistoryEstimatorConfig, chainID, nil)
	estimator := gas.NewEvmFeeEstimator(lggr, fh, true, gasEstimationConfig, client)
	err := estimator.Start(context.TODO())
	if err != nil {
		lggr.Fatal("Couldn't start estimator!", err)
		return nil, err
	}
	time.Sleep(3 * time.Second)
	return estimator, nil
}

func connectRPC(ctx context.Context, rpc string) (*clientwrappers.GethClient, *big.Int, func(), error) {
	c, err := ethclient.DialContext(ctx, rpc)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("dial RPC: %w", err)
	}
	client := clientwrappers.NewGethClient(c)
	chainID, err := client.ChainID(ctx)
	if err != nil {
		c.Close()
		return nil, nil, nil, fmt.Errorf("fetch chain ID: %w", err)
	}
	return client, chainID, c.Close, nil
}

func waitForTransactions(ctx context.Context, lggr logger.Logger, store *storage.InMemoryStoreManager, from common.Address) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		unstarted, err := store.CountUnstartedTransactions(from)
		if err != nil {
			return fmt.Errorf("count unstarted transactions: %w", err)
		}
		_, unconfirmed, err := store.FetchUnconfirmedTransactionAtNonceWithCount(ctx, 0, from)
		if err != nil {
			return fmt.Errorf("count unconfirmed transactions: %w", err)
		}
		lggr.Infow("Waiting for transactions", "unstarted", unstarted, "unconfirmed", unconfirmed)
		if unstarted == 0 && unconfirmed == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
