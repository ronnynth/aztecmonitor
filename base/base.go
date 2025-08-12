package base

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	labels = []string{"host_name", "host_ip", "node_version", "l1_chain_id", "address"}

	AztecNodeStatus = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "aztec_node_status",
		Help: "Health status of Aztec node (1=healthy, 0=unhealthy)",
	}, labels)

	AztecLatestNumber = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "aztec_latest_number",
		Help: "Latest block number on Aztec L2",
	}, labels)

	AztecProvenNumber = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "aztec_proven_number",
		Help: "Latest proven block number on Aztec L2",
	}, labels)

	AztecFinalizedStatus = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "aztec_finalized_number",
		Help: "Latest finalized block number on Aztec L2",
	}, labels)

	AddressL1Balance = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "address_l1_balance",
		Help: "L1 ETH balance of the monitored address",
	}, labels)

	AztecP2PStatus = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "aztec_p2p_status",
		Help: "P2P TCP port connectivity status (1=connected, 0=disconnected)",
	}, labels)
)

func init() {
	prometheus.MustRegister(AztecNodeStatus)
	prometheus.MustRegister(AztecLatestNumber)
	prometheus.MustRegister(AztecProvenNumber)
	prometheus.MustRegister(AztecFinalizedStatus)
	prometheus.MustRegister(AddressL1Balance)
	prometheus.MustRegister(AztecP2PStatus)
}

type CheckerTrait interface {
	Start()

	GetChainName() string
	GetHostName() string
	GetChainId() string
	GetNodeVersion() string
	GetProtocolName() string
}

// BaseChecker provides common functionality for all checker implementations
type BaseChecker struct {
	ChainName    string
	HostName     string
	ChainId      string
	NodeVersion  string
	ProtocolName string
}

// CheckSecondToTicker converts check_second to ticker, with default fallback
func CheckSecondToTicker(checkSecond int, defaultSeconds int) *time.Ticker {
	if checkSecond <= 0 {
		checkSecond = defaultSeconds
	}
	return time.NewTicker(time.Duration(checkSecond) * time.Second)
}

// WaitForContextOrTicker waits for either context cancellation or ticker
func WaitForContextOrTicker(ctx context.Context, ticker *time.Ticker) bool {
	select {
	case <-ctx.Done():
		return false // context cancelled
	case <-ticker.C:
		return true // ticker fired
	}
}
