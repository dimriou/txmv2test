package main

import (
	"context"
	"math/big"
	"time"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"

	"github.com/smartcontractkit/chainlink-evm/pkg/config/chaintype"
	"github.com/smartcontractkit/chainlink-evm/pkg/gas"

	"github.com/smartcontractkit/chainlink-evm/pkg/txm/clientwrappers"

	"github.com/dimriou/txmv2test/config"
)

func main() {
	simpleEth()
	//hederaTest()
	//MultiOFA()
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
