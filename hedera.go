package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"

	"github.com/smartcontractkit/chainlink-evm/pkg/assets"
	"github.com/smartcontractkit/chainlink-evm/pkg/config/chaintype"
	"github.com/smartcontractkit/chainlink-evm/pkg/gas"

	"github.com/smartcontractkit/chainlink-evm/pkg/txm"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/clientwrappers"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/storage"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/types"

	"github.com/dimriou/txmv2test/config"
)

func hederaTest() {
	envVars, err := config.LoadAppConfig("env.toml")
	if err != nil || envVars == nil {
		log.Fatal(err)
	}

	// Configs for Ethereum Sepolia
	appConfigs := config.GasEstimator{
		EIP1559DynamicFeesF: true,
		BumpPercentF:        20,
		BumpThresholdF:      1,
		BumpMinF:            assets.NewWeiI(1),
		LimitDefaultF:       50000,
		LimitMultiplierF:    1,
		EstimateLimitF:      true,
		PriceMaxF:           assets.Ether(1),
		ModeF:               "FeeHistory",
		FeeHistoryF: &config.FeeHistory{
			CacheTimeoutF: 3 * time.Second,
		},
		BlockHistoryF: &config.BlockHistory{
			BlockHistorySizeF:      0,
			TransactionPercentileF: 55,
		},
	}

	// Init Logger.
	lggr, err := logger.NewWith(func(cfg *zap.Config) {
		cfg.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("15:04:05.000000000")
		cfg.Level.SetLevel(zap.DebugLevel)
		cfg.Development = true
		cfg.OutputPaths = []string{"stdout"}
	})

	if err != nil {
		log.Fatal(err)
	}

	// Dial Ethereum Client.
	c, err := ethclient.Dial(envVars.RPC)
	if err != nil {
		lggr.Fatal("Couldn't connect to client!", err)
		return
	}

	// Create a client wrapper provided by the TXMv2 to comply with Core's MultiNode interface (MultiNode can still be used).
	client := clientwrappers.NewGethClient(c)
	chainID, err := client.ChainID(context.TODO())
	if err != nil {
		lggr.Fatal("Error fetching chainID", err)
		return
	}

	fhConfig := gas.FeeHistoryEstimatorConfig{
		BumpPercent:      appConfigs.BumpPercent(),
		CacheTimeout:     appConfigs.FeeHistory().CacheTimeout(),
		EIP1559:          appConfigs.EIP1559DynamicFees(),
		BlockHistorySize: uint64(appConfigs.BlockHistory().BlockHistorySize()),
		RewardPercentile: float64(appConfigs.BlockHistory().TransactionPercentile()),
	}

	// Init estimator (only FeeHistory estimator is supported outside the Core node).
	estimator, err := initFeeHistoryEstimator(lggr, client, chainID, fhConfig, appConfigs)
	if err != nil {
		lggr.Fatal("Error during estimator init", err)
		return
	}

	// Init Dummy Keystore
	keystore := txm.NewKeystore(chainID)
	if err := keystore.Add(envVars.PrivateKey); err != nil {
		lggr.Fatal("Error adding key to keystore", err)
		return
	}

	// AttemptBuilder creates new attempts using Gas Estimator's estimates and signs them using the Keystore
	ab := txm.NewAttemptBuilder(appConfigs.PriceMaxKey, estimator, keystore, appConfigs.LimitDefaultF, false)

	// Init InMemory storage instead of a Database.
	store := storage.NewInMemoryStoreManager(lggr, chainID)
	fromAddress := common.HexToAddress(envVars.FromAddress)
	if err := store.Add(fromAddress); err != nil {
		lggr.Fatal("Error adding address to InMemory store", err)
		return
	}

	// Init TXMv2
	txmConfig := txm.Config{
		EIP1559:             appConfigs.EIP1559DynamicFees(),
		BlockTime:           appConfigs.FeeHistory().CacheTimeout(),
		RetryBlockThreshold: uint16(appConfigs.BumpThreshold()),
		EmptyTxLimitDefault: appConfigs.LimitDefaultF,
	}
	stuckConfig := txm.StuckTxDetectorConfig{
		BlockTime:             appConfigs.FeeHistory().CacheTimeout(),
		StuckTxBlockThreshold: 5,
	}
	td := txm.NewStuckTxDetector(lggr, chaintype.ChainHedera, stuckConfig)
	metrics := txm.NewTxmMetrics(lggr, chainID)
	txm := txm.NewTxm(lggr, chainID, client, ab, store, td, txmConfig, keystore, nil, metrics)
	err = txm.Start(context.Background())
	if err != nil {
		lggr.Fatal("Failed to start txm", err)
		return
	}
	// =======================Add your logic here==============================

	//toAddress := common.HexToAddress("0x3fac80b3Ff1b08336D823b9eeA6D81f9089F1c54")
	toAddress := common.HexToAddress("0xd4dc5f0a891381d09d6437482a0e4e2dca4accaa")
	//data := "0x0000000000000000000000000000000000000000000000000000000069f8a7b701020300000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000080000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000040000000000000000000000000000000000000000000000000000000037fcb03e0000000000000000000000000000000000000000000000000000000037fd9da60000000000000000000000000000000000000000000000000000000037fe1b400000000000000000000000000000000000000000000000000000000037ff05a0"
	data := "0xb1dc65a400014cdb0bb46b565ce4e8431cddf234992433fcb7135b8a858077e4b8153fbf0000000000000000000000000000000000000000000000000000000004aaf8068b535dc3e7bfa9521aa46f063dcc8f7c8ec5ba4b7c79a4e6f05f0427b5c2183700000000000000000000000000000000000000000000000000000000000000e00000000000000000000000000000000000000000000000000000000000000220000000000000000000000000000000000000000000000000000000000000028001010000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000120000000000000000000000000000000000000000000000000000000006a088344000301020000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000800000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000400000000000000000000000000000000000000000000000000000000008bc8e300000000000000000000000000000000000000000000000000000000008bcd5900000000000000000000000000000000000000000000000000000000008bda7900000000000000000000000000000000000000000000000000000000008bda790000000000000000000000000000000000000000000000000000000000000002d654bb6891de64fa42d384086871f4c6ed76963076f9fa4761dc3112d28f220e3f3093daf532cdaa90dbfd09591c7d64563198b0f4363858c83424e667b7f38100000000000000000000000000000000000000000000000000000000000000024fd948a02009ff36eb36692aa181e272e77f00ceedf30fc5e08e46239eefa09455308b7ecfae79c60bfd0419f698df1d797847016e68a8b16279f0ac110f051d"
	for range 2 {
		//Create request
		txRequest := types.TxRequest{
			ChainID:     chainID,
			FromAddress: fromAddress,
			ToAddress:   toAddress,
			//Value:             big.NewInt(10_000_000_001),
			Data:              common.FromHex(data),
			SpecifiedGasLimit: 200000,
		}

		_, err = txm.CreateTransaction(context.TODO(), &txRequest) // Transaction is created
		if err != nil {
			lggr.Fatal("Failed to create transaction", err)
			return
		}

		txm.Trigger(fromAddress) // Trigger instantly triggers the TXM instead of waiting for the next cycle.
		//time.Sleep(14 * time.Second)
	}
	// ========================================================================

	// =========================Confirmation Loop==============================
	// This loop is not required but it's added in this example to confirm the broadcasted transactions
	// before we close TXMv2. TXMv2 is a service and will do that automatically as long as it's running.
	for {
		unstartedCount, err := store.CountUnstartedTransactions(fromAddress)
		if err != nil {
			lggr.Fatal("Failed to get unstarted transaction count", err)
			return
		}
		_, unconfirmedCount, _ := store.FetchUnconfirmedTransactionAtNonceWithCount(context.TODO(), 0, fromAddress)
		fmt.Println("Unstarted: ", unstartedCount, " - Unconfirmed: ", unconfirmedCount)
		if unstartedCount == 0 && unconfirmedCount == 0 {
			break
		}
		time.Sleep(4 * time.Second)
	}
	if err := txm.Close(); err != nil {
		lggr.Fatal("Failed to close txm ", err)
	}
	if err := estimator.Close(); err != nil {
		lggr.Fatal("Failed to close estimator ", err)
	}
	lggr.Debug("Thanks for using TXMv2!")
	// ========================================================================
}
