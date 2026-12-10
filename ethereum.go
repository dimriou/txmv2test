package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/url"
	"time"

	"github.com/dimriou/txmv2test/config"
	"github.com/ethereum/go-ethereum/common"
	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	"github.com/smartcontractkit/chainlink-common/pkg/sqlutil"
	"github.com/smartcontractkit/chainlink-evm/pkg/assets"
	"github.com/smartcontractkit/chainlink-evm/pkg/config/chaintype"
	"github.com/smartcontractkit/chainlink-evm/pkg/config/toml"
	"github.com/smartcontractkit/chainlink-evm/pkg/gas"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/clientwrappers/dualbroadcast"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/storage"
	"github.com/smartcontractkit/chainlink-evm/pkg/txm/types"
	txmgrtypes "github.com/smartcontractkit/chainlink-framework/chains/txmgr/types"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func simpleEth() {
	envVars, err := config.LoadAppConfig("env.toml")
	if err != nil || envVars == nil {
		log.Fatal(err)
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

	cli, chainID, closeRPC, err := connectRPC(context.Background(), envVars.RPC)
	if err != nil {
		lggr.Fatal(err)
		return
	}
	defer closeRPC()

	priceMaxEth := assets.Ether(10)
	fhConfig := gas.FeeHistoryEstimatorConfig{
		BumpPercent:      20,
		CacheTimeout:     8 * time.Second,
		EIP1559:          true,
		BlockHistorySize: 4,
		RewardPercentile: 55,
	}

	// We're forced to pass these configs via interfaces due to Core node's requirements.
	limitConfig := config.LimitEstimationConfig{
		LimitDefaultValue:    22000,
		LimitMultiplierValue: 1,
	}

	// Init estimator
	estimator, err := initFeeHistoryEstimator(lggr, cli, chainID, fhConfig, limitConfig)
	if err != nil {
		lggr.Fatal("Error during estimator init", err)
	}

	// Init Dummy Keystore
	keystore := txm.NewKeystore(chainID)
	if err := keystore.Add(envVars.PrivateKey); err != nil {
		lggr.Fatal("Error adding key to keystore", err)
		return
	}

	// AttemptBuilder creates new attempts using Gas Estimator's estimates and signs them using the Keystore
	ab := txm.NewAttemptBuilder(func(a common.Address) *assets.Wei { return priceMaxEth }, estimator, keystore, limitConfig.LimitDefaultValue, false)

	// Init InMemory storage instead of a Database.
	store := storage.NewInMemoryStoreManager(lggr, chainID)
	fromAddress := common.HexToAddress(envVars.FromAddress)
	if err := store.Add(fromAddress); err != nil {
		lggr.Fatal("Error adding address to InMemory store", err)
		return
	}

	// Init TXMv2
	txmConfig := txm.Config{
		EIP1559:             true,
		BlockTime:           11 * time.Second,
		RetryBlockThreshold: 3,
		EmptyTxLimitDefault: 22000,
	}

	txmMetrics := txm.NewNoopTxmMetrics()
	txm := txm.NewTxm(lggr, chainID, cli, ab, store, nil, txmConfig, keystore, nil, txmMetrics)

	if err = txm.Start(context.TODO()); err != nil {
		lggr.Fatal(fmt.Sprintf("couldn't start txm: %v", err))
		return
	}

	// =======================Add your logic here==============================

	for range 2 {
		//Create request
		txRequest := types.TxRequest{
			ChainID:           chainID,
			FromAddress:       fromAddress,
			ToAddress:         common.Address{},
			Value:             big.NewInt(1),
			SpecifiedGasLimit: 25000,
		}

		_, err = txm.CreateTransaction(context.TODO(), &txRequest) // Transaction is created
		if err != nil {
			lggr.Fatal("Failed to create transaction", err)
			return
		}

		txm.Trigger(fromAddress) // Trigger instantly triggers the TXM instead of waiting for the next cycle.
	}
	// ========================================================================

	// =========================Confirmation Loop==============================
	if err := waitForTransactions(context.Background(), lggr, store, fromAddress); err != nil {
		lggr.Errorw("Failed to wait for transactions", "err", err)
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

func simpleEthArb(name string, eip1559 bool, blockHistorySize uint16) {
	envVars, err := config.LoadAppConfig("env.toml")
	if err != nil || envVars == nil {
		log.Fatal(err)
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
	lggr = logger.Named(lggr, name)
	lggr.Infow("Starting Arbitrum TXM test", "eip1559", eip1559, "blockHistorySize", blockHistorySize)

	cli, chainID, closeRPC, err := connectRPC(context.Background(), envVars.RPC)
	if err != nil {
		lggr.Fatal(err)
		return
	}
	defer closeRPC()

	priceMaxEth := assets.Ether(10)

	// We're forced to pass these configs via interfaces due to Core node's requirements.
	limitConfig := config.LimitEstimationConfig{
		LimitDefaultValue:    22000,
		LimitMultiplierValue: 1,
	}

	arbOracleType := toml.DAOracleArbitrum
	cfg := config.GasEstimator{
		ModeF:               "Arbitrum",
		EIP1559DynamicFeesF: eip1559,
		LimitMaxF:           1_000_000_000,
		BumpPercentF:        20,
		BumpMinF:            assets.NewWeiI(1),
		LimitMultiplierF:    1,
		PriceMaxF:           priceMaxEth,
		PriceDefaultF:       assets.GWei(1),
		FeeCapDefaultF:      assets.GWei(1000),
		DAOracleF: &config.DAOracle{
			OracleTypeF: &arbOracleType,
		},
		FeeHistoryF: &config.FeeHistory{
			CacheTimeoutF: 2 * time.Second,
			ChainTypeF:    chaintype.ChainArbitrum,
		},
		BlockHistoryF: &config.BlockHistory{
			BlockHistorySizeF:      blockHistorySize,
			TransactionPercentileF: 60,
		},
	}

	estimator, err := initGasEstimator(lggr, cli, chainID, cfg, chaintype.ChainArbitrum)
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
	ab := txm.NewAttemptBuilder(func(a common.Address) *assets.Wei { return priceMaxEth }, estimator, keystore, limitConfig.LimitDefaultValue, true)

	// Init InMemory storage instead of a Database.
	store := storage.NewInMemoryStoreManager(lggr, chainID)
	fromAddress := common.HexToAddress(envVars.FromAddress)
	if err := store.Add(fromAddress); err != nil {
		lggr.Fatal("Error adding address to InMemory store", err)
		return
	}

	// Init TXMv2
	retryThreshold := uint16(0)
	if eip1559 {
		retryThreshold = 5
	}
	txmConfig := txm.Config{
		EIP1559:             eip1559,
		BlockTime:           2 * time.Second,
		RetryBlockThreshold: retryThreshold,
		EmptyTxLimitDefault: 22000,
	}

	txmMetrics := txm.NewNoopTxmMetrics()
	txm := txm.NewTxm(lggr, chainID, cli, ab, store, nil, txmConfig, keystore, nil, txmMetrics)

	if err = txm.Start(context.TODO()); err != nil {
		lggr.Fatal(fmt.Sprintf("couldn't start txm: %v", err))
		return
	}

	// =======================Add your logic here==============================

	payloads := [][]byte{
		nil,
		[]byte("arbitrum-l1-calldata-gas-limit-test"),
	}
	for _, data := range payloads {
		txRequest := types.TxRequest{
			ChainID:           chainID,
			FromAddress:       fromAddress,
			ToAddress:         fromAddress,
			Value:             big.NewInt(1),
			Data:              data,
			SpecifiedGasLimit: 22_000,
		}

		_, err = txm.CreateTransaction(context.TODO(), &txRequest)
		if err != nil {
			lggr.Fatal("Failed to create transaction", err)
			return
		}

		txm.Trigger(fromAddress)
		time.Sleep(500 * time.Millisecond)
	}
	// ========================================================================

	// =========================Confirmation Loop==============================
	if err := waitForTransactions(context.Background(), lggr, store, fromAddress); err != nil {
		lggr.Errorw("Failed to wait for transactions", "err", err)
	}
	if err := txm.Close(); err != nil {
		lggr.Fatal("Failed to close txm ", err)
	}
	if err := estimator.Close(); err != nil {
		lggr.Fatal("Failed to close estimator ", err)
	}
	lggr.Infow("Finished Arbitrum TXM test", "name", name)
}

func MultiOFA() {
	envVars, err := config.LoadAppConfig("env.toml")
	if err != nil || envVars == nil {
		log.Fatal(err)
	}

	// Configs for Ethereum Sepolia
	appConfigs := config.GasEstimator{
		EIP1559DynamicFeesF: true,
		BumpPercentF:        20,
		BumpThresholdF:      6,
		LimitDefaultF:       30000,
		LimitMultiplierF:    1,
		PriceMaxF:           assets.Ether(700),
		ModeF:               "FeeHistory",
		FeeHistoryF: &config.FeeHistory{
			CacheTimeoutF: 2 * time.Second,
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

	client, chainID, closeRPC, err := connectRPC(context.Background(), envVars.RPC)
	if err != nil {
		lggr.Fatal(err)
		return
	}
	defer closeRPC()

	// Init estimator (only FeeHistory estimator is supported outside the Core node).
	estimator, err := initGasEstimator(lggr, client, chainID, appConfigs, "")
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

	fbURL, err := url.Parse("https://rpc-sepolia.flashbots.net/fast")
	if err != nil {
		lggr.Fatal("Error parsing URL: ", err)
	}
	novaURL, err := url.Parse("https://eth.novarpc.xyz/")
	if err != nil {
		lggr.Fatal("Error parsing URL: ", err)
	}
	bundles := true
	//fbClient := dualbroadcast.NewFlashbotsClient(lggr, client, keystore, customURL, store, &bundles)
	//metaClient, err := dualbroadcast.NewMetaClient(lggr, client, keystore, customURL, chainID, store, nil, txm.NewTxmMetrics(lggr, chainID))
	//if err != nil {
	//	lggr.Fatal("Error creating meta client: ", err)
	//}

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
	td := txm.NewStuckTxDetector(lggr, "hedera", stuckConfig)
	//eh := dualbroadcast.NewErrorHandler()
	metrics := txm.NewTxmMetrics(lggr, chainID)
	mc, err := dualbroadcast.NewMultiOfaClient(lggr, client, keystore, []*url.URL{fbURL, novaURL}, chainID, store, &bundles)
	if err != nil {
		lggr.Fatal("Error creating multi ofa client: ", err)
	}
	txm := txm.NewTxm(lggr, chainID, mc, ab, store, td, txmConfig, keystore, nil, metrics)
	err = txm.Start(context.Background())
	if err != nil {
		lggr.Fatal("Failed to start txm", err)
		return
	}
	// =======================Add your logic here==============================
	dB := true
	params := "auctionTimeout=2000&builder=flashbots&builder=beaverbuild.org&builder=Titan&canRevert=true&hint=full&originId=chainlink&refund=0xbc1Be4cC8790b0C99cff76100E0e6d01E32C6A2C:20"

	toAddress := common.HexToAddress("0x9aa888f5acdc6ac3dfb84103b798722396f7ceee")
	mm := txmgrtypes.TxMeta[common.Address, common.Hash]{DualBroadcast: &dB, DualBroadcastParams: &params, FwdrDestAddress: &toAddress}
	var meta *sqlutil.JSON
	raw, mErr := json.Marshal(mm)
	if mErr != nil {
		lggr.Fatal("Failed to marshal json params", err)
	}
	m := sqlutil.JSON(raw)
	meta = &m

	//data := "0x6fadcf7200000000000000000000000062619470fcba2ae5c2dc22c18cf5251c09c1e61800000000000000000000000000000000000000000000000000000000000000400000000000000000000000000000000000000000000000000000000000000424ba0cb29e00011e0776b32207142848e5bdb8abe318d75aa0543fd7bb1a8746b46da3539d00000000000000000000000000000000000000000000000000000000005290010e18539b4e766c578235a63aaa0695e5919eb338553f1040fc861102ee69fec500000000000000000000000000000000000000000000000000000000000000e000000000000000000000000000000000000000000000000000000000000002e00000000000000000000000000000000000000000000000000000000000000380000100000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001e00000000000000000000000000000000000000000000000000000000069e88f2f010504020309000708060000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000800000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000a00000000000000000000000000000000000000000000000000000000010e89d000000000000000000000000000000000000000000000000000000000010e8a7c00000000000000000000000000000000000000000000000000000000010e8db800000000000000000000000000000000000000000000000000000000010e8f5a00000000000000000000000000000000000000000000000000000000010e901200000000000000000000000000000000000000000000000000000000010e901200000000000000000000000000000000000000000000000000000000010eb15700000000000000000000000000000000000000000000000000000000010eb15700000000000000000000000000000000000000000000000000000000010eb15700000000000000000000000000000000000000000000000000000000010eb84c00000000000000000000000000000000000000000000000000000000000000045afed57a618f0ba34d93768a1bb6c927513b2001d4b25d9ba1118546cd2521438047737d97681d0975cec1b3751f803402f38ccf9e02c965d6593f275ced6a0b294eda292459a843750c3a36f7e208d8142ad4aabb380a317d3959236fe81b9402d2f2cb2e3e0710a46e103459c0d4065beeb371117f555ca162132c5599e5cb000000000000000000000000000000000000000000000000000000000000000428aa2a7b1b6a299b42f989b3b1dc3de2c75df720ebd3029428a8bbf8ee5d3b7c646508b2dcf9b2486787fba38942ffe79a7791e870907ef89e4a08cd18365028290d62c2484dc23bc098a182c2999df8e0ea34ebf839e0cd9a97f90a63d6b31905b8e59ddead3fbb41f8832688fa4c52eb5f1ea741664034441cf9790120b49500000000000000000000000000000000000000000000000000000000"
	data := ""
	for range 3 {
		//Create request
		txRequest := types.TxRequest{
			ChainID:           chainID,
			FromAddress:       fromAddress,
			ToAddress:         toAddress,
			Value:             big.NewInt(1),
			Data:              common.FromHex(data),
			SpecifiedGasLimit: 100000,
			Meta:              meta,
		}

		_, err = txm.CreateTransaction(context.TODO(), &txRequest) // Transaction is created
		if err != nil {
			lggr.Fatal("Failed to create transaction", err)
			return
		}

		txm.Trigger(fromAddress) // Trigger instantly triggers the TXM instead of waiting for the next cycle.
		time.Sleep(14 * time.Second)
	}
	time.Sleep(30 * time.Second)
	// ========================================================================

	// =========================Confirmation Loop==============================
	if err := waitForTransactions(context.Background(), lggr, store, fromAddress); err != nil {
		lggr.Errorw("Failed to wait for transactions", "err", err)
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
