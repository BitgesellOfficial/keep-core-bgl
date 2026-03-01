package ethereum

import (
	"bytes"
	"fmt"
	"github.com/keep-network/keep-common/pkg/chain/ethereum/ethutil"
	"github.com/keep-network/keep-core/pkg/chain/ethereum/beacon/gen/abi"
	"github.com/keep-network/keep-core/pkg/protocol/group"
	"math/big"
	"sort"

	"github.com/ethereum/go-ethereum/crypto"
	beaconchain "github.com/keep-network/keep-core/pkg/beacon/chain"
	"github.com/keep-network/keep-core/pkg/beacon/event"
	"github.com/keep-network/keep-core/pkg/subscription"

	"github.com/ethereum/go-ethereum/common"
	"github.com/keep-network/keep-common/pkg/chain/ethereum"
	"github.com/keep-network/keep-core/pkg/chain"
	"github.com/keep-network/keep-core/pkg/chain/ethereum/beacon/gen/contract"
	"github.com/keep-network/keep-core/pkg/operator"
)

// Definitions of contract names.
const (
	RandomBeaconContractName = "RandomBeacon"
)

var errNotImplemented = fmt.Errorf("not implemented")

// BeaconChain represents a beacon-specific chain handle.
type BeaconChain struct {
	*baseChain

	randomBeacon  *contract.RandomBeacon
	sortitionPool *contract.BeaconSortitionPool
}

// newBeaconChain construct a new instance of the beacon-specific Ethereum
// chain handle.
func newBeaconChain(
	config ethereum.Config,
	baseChain *baseChain,
) (*BeaconChain, error) {
	randomBeaconAddress, err := config.ContractAddress(RandomBeaconContractName)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to resolve %s contract address: [%v]",
			RandomBeaconContractName,
			err,
		)
	}

	randomBeacon, err :=
		contract.NewRandomBeacon(
			randomBeaconAddress,
			baseChain.chainID,
			baseChain.key,
			baseChain.client,
			baseChain.nonceManager,
			baseChain.miningWaiter,
			baseChain.blockCounter,
			baseChain.transactionMutex,
		)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to attach to RandomBeacon contract: [%v]",
			err,
		)
	}

	sortitionPoolAddress, err := randomBeacon.SortitionPool()
	if err != nil {
		return nil, fmt.Errorf(
			"failed to get sortition pool address: [%v]",
			err,
		)
	}

	sortitionPool, err :=
		contract.NewBeaconSortitionPool(
			sortitionPoolAddress,
			baseChain.chainID,
			baseChain.key,
			baseChain.client,
			baseChain.nonceManager,
			baseChain.miningWaiter,
			baseChain.blockCounter,
			baseChain.transactionMutex,
		)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to attach to BeaconSortitionPool contract: [%v]",
			err,
		)
	}

	return &BeaconChain{
		baseChain:     baseChain,
		randomBeacon:  randomBeacon,
		sortitionPool: sortitionPool,
	}, nil
}

// GetConfig returns the expected configuration of the random beacon.
// TODO: Adjust to the random beacon v2 requirements.
func (bc *BeaconChain) GetConfig() *beaconchain.Config {
	groupSize := 64
	honestThreshold := 33
	resultPublicationBlockStep := 5
	relayEntryTimeout := groupSize * resultPublicationBlockStep

	return &beaconchain.Config{
		GroupSize:                  groupSize,
		HonestThreshold:            honestThreshold,
		ResultPublicationBlockStep: uint64(resultPublicationBlockStep),
		RelayEntryTimeout:          uint64(relayEntryTimeout),
	}
}

// Staking returns address of the TokenStaking contract the RandomBeacon is
// connected to.
func (bc *BeaconChain) Staking() (chain.Address, error) {
	stakingContractAddress, err := bc.randomBeacon.Staking()
	if err != nil {
		return "", fmt.Errorf(
			"failed to get the token staking address: [%w]",
			err,
		)
	}

	return chain.Address(stakingContractAddress.String()), nil
}

// OperatorToStakingProvider returns the staking provider address for the
// operator. If the staking provider has not been registered for the
// operator, the returned address is empty and the boolean flag is set to false
// If the staking provider has been registered, the address is not empty and the
// boolean flag indicates true.
func (bc *BeaconChain) OperatorToStakingProvider() (chain.Address, bool, error) {
	stakingProvider, err := bc.randomBeacon.OperatorToStakingProvider(bc.key.Address)
	if err != nil {
		return "", false, fmt.Errorf(
			"failed to map operator [%v] to a staking provider: [%v]",
			bc.key.Address,
			err,
		)
	}

	if (stakingProvider == common.Address{}) {
		return "", false, nil
	}

	return chain.Address(stakingProvider.Hex()), true, nil
}

// EligibleStake returns the current value of the staking provider's eligible
// stake. Eligible stake is defined as the currently authorized stake minus the
// pending authorization decrease. Eligible stake is what is used for operator's
// weight in the sortition pool. If the authorized stake minus the pending
// authorization decrease is below the minimum authorization, eligible stake
// is 0.
func (bc *BeaconChain) EligibleStake(stakingProvider chain.Address) (*big.Int, error) {
	eligibleStake, err := bc.randomBeacon.EligibleStake(common.HexToAddress(stakingProvider.String()))
	if err != nil {
		return nil, fmt.Errorf(
			"failed to get eligible stake for staking provider %s: [%w]",
			stakingProvider,
			err,
		)
	}

	return eligibleStake, nil
}

// IsPoolLocked returns true if the sortition pool is locked and no state
// changes are allowed.
func (bc *BeaconChain) IsPoolLocked() (bool, error) {
	return bc.sortitionPool.IsLocked()
}

// IsOperatorInPool returns true if the operator is registered in the
// sortition pool.
func (bc *BeaconChain) IsOperatorInPool() (bool, error) {
	return bc.randomBeacon.IsOperatorInPool(bc.key.Address)
}

// IsOperatorUpToDate checks if the operator's authorized stake is in sync
// with operator's weight in the sortition pool.
// If the operator's authorized stake is not in sync with sortition pool
// weight, function returns false.
// If the operator is not in the sortition pool and their authorized stake
// is non-zero, function returns false.
func (bc *BeaconChain) IsOperatorUpToDate() (bool, error) {
	return bc.randomBeacon.IsOperatorUpToDate(bc.key.Address)
}

// JoinSortitionPool executes a transaction to have the operator join the
// sortition pool.
func (bc *BeaconChain) JoinSortitionPool() error {
	_, err := bc.randomBeacon.JoinSortitionPool()
	return err
}

// UpdateOperatorStatus executes a transaction to update the operator's state in
// the sortition pool.
func (bc *BeaconChain) UpdateOperatorStatus() error {
	_, err := bc.randomBeacon.UpdateOperatorStatus(bc.key.Address)
	return err
}

// IsEligibleForRewards checks whether the operator is eligible for rewards or
// not.
func (bc *BeaconChain) IsEligibleForRewards() (bool, error) {
	return bc.sortitionPool.IsEligibleForRewards(bc.key.Address)
}

// Checks whether the operator is able to restore their eligibility for rewards
// right away.
func (bc *BeaconChain) CanRestoreRewardEligibility() (bool, error) {
	return bc.sortitionPool.CanRestoreRewardEligibility(bc.key.Address)
}

// Restores reward eligibility for the operator.
func (bc *BeaconChain) RestoreRewardEligibility() error {
	_, err := bc.sortitionPool.RestoreRewardEligibility(bc.key.Address)
	return err
}

// Returns true if the chaosnet phase is active, false otherwise.
func (bc *BeaconChain) IsChaosnetActive() (bool, error) {
	return bc.sortitionPool.IsChaosnetActive()
}

// Returns true if operator is a beta operator, false otherwise.
// Chaosnet status does not matter.
func (bc *BeaconChain) IsBetaOperator() (bool, error) {
	return bc.sortitionPool.IsBetaOperator(bc.key.Address)
}

// GetOperatorID returns the ID number of the given operator address. An ID
// number of 0 means the operator has not been allocated an ID number yet.
func (bc *BeaconChain) GetOperatorID(
	operatorAddress chain.Address,
) (chain.OperatorID, error) {
	return bc.sortitionPool.GetOperatorID(
		common.HexToAddress(operatorAddress.String()),
	)
}

// SelectGroup returns the group members for the group generated by
// the given seed. This function can return an error if the beacon chain's
// state does not allow for group selection at the moment.
func (bc *BeaconChain) SelectGroup(seed *big.Int) (*beaconchain.GroupSelectionResult, error) {
	groupSize := big.NewInt(int64(bc.GetConfig().GroupSize))
	seedBytes := [32]byte{}
	seed.FillBytes(seedBytes[:])

	// TODO: Replace with a call to the RandomBeacon.selectGroup function.
	operatorsIDs, err := bc.sortitionPool.SelectGroup(groupSize, seedBytes)
	if err != nil {
		return nil, fmt.Errorf(
			"cannot select group in the sortition pool: [%v]",
			err,
		)
	}

	operatorsAddresses, err := bc.sortitionPool.GetIDOperators(operatorsIDs)
	if err != nil {
		return nil, fmt.Errorf(
			"cannot convert operators' IDs to addresses: [%v]",
			err,
		)
	}

	// Should not happen as this is guaranteed by the contract but, just in case.
	if len(operatorsIDs) != len(operatorsAddresses) {
		return nil, fmt.Errorf("operators IDs and addresses mismatch")
	}

	ids := make([]chain.OperatorID, len(operatorsIDs))
	addresses := make([]chain.Address, len(operatorsIDs))
	for i := range ids {
		ids[i] = operatorsIDs[i]
		addresses[i] = chain.Address(operatorsAddresses[i].String())
	}

	return &beaconchain.GroupSelectionResult{
		OperatorsIDs:       ids,
		OperatorsAddresses: addresses,
	}, nil

}

func (bc *BeaconChain) OnGroupRegistered(
	handler func(groupRegistration *event.GroupRegistred),
) subscription.EventSubscription {
	onEvent := func(
		groupId uint64,
		groupPublicKey common.Hash,
		blockNumber uint64,
	) {
		handler(&event.GroupRegistred{
			GroupId:        groupId,
			GroupPublicKey: groupPublicKey,
			BlockNumber:    blockNumber,
		})
	}

	return bc.randomBeacon.GroupRegisteredEvent(nil, nil, nil).OnEvent(onEvent)
}

func (bc *BeaconChain) IsGroupRegistered(groupPublicKey []byte) (bool, error) {

	groups, err := bc.randomBeacon.GetGroupsRegistry()
	if err != nil {
		return false, fmt.Errorf(
			"cannot GetGroupsRegistry [%v]", err)
	}
	for _, group := range groups {
		if bytes.Equal(group[:], groupPublicKey) {
			return true, nil
		}
	}

	return false, nil
}

// TODO: Implement a real IsStaleGroup function.
func (bc *BeaconChain) IsStaleGroup(groupPublicKey []byte) (bool, error) {
	return false, nil
}

func (bc *BeaconChain) OnDKGStarted(
	handler func(event *event.DKGStarted),
) subscription.EventSubscription {
	onEvent := func(
		seed *big.Int,
		blockNumber uint64,
	) {
		handler(&event.DKGStarted{
			Seed:        seed,
			BlockNumber: blockNumber,
		})
	}

	return bc.randomBeacon.DkgStartedEvent(nil, nil).OnEvent(onEvent)
}

func (bc *BeaconChain) SubmitDKGResult(
	participantIndex beaconchain.GroupMemberIndex,
	dkgResult *beaconchain.DKGResult,
	signatures map[beaconchain.GroupMemberIndex][]byte,
	operatingMemberIndexes []group.MemberIndex,
	groupSelectionResult *beaconchain.GroupSelectionResult,
) error {
	misbehavedMembersIndices := []uint8{}

	resultSigningMembersIndices, signatureBytes, err := convertSignaturesToChainFormat(
		signatures,
	)

	signingMembersIndices := make([]*big.Int, len(resultSigningMembersIndices))
	for i, memberIndex := range resultSigningMembersIndices {
		signingMembersIndices[i] = big.NewInt(int64(memberIndex))
	}

	// Sort operatingOperatorsIDs slice in ascending order as the slice
	// holding the operators IDs used to compute the members hash is
	// expected to be sorted in the same way.
	sort.Slice(operatingMemberIndexes[:], func(i, j int) bool {
		return operatingMemberIndexes[i] < operatingMemberIndexes[j]
	})

	operatingOperatorsIDs := make([]chain.OperatorID, len(operatingMemberIndexes))
	for i, operatingMemberIndex := range operatingMemberIndexes {
		operatingOperatorsIDs[i] =
			groupSelectionResult.OperatorsIDs[operatingMemberIndex-1]
	}

	membersHash, err := computeOperatorsIDsHash(operatingOperatorsIDs)
	if err != nil {
		return fmt.Errorf("could not compute members hash: [%v]", err)
	}

	result := abi.BeaconDkgResult{
		SubmitterMemberIndex:     big.NewInt(int64(participantIndex)),
		GroupPubKey:              dkgResult.GroupPublicKey,
		MisbehavedMembersIndices: misbehavedMembersIndices,
		Signatures:               signatureBytes,
		SigningMembersIndices:    signingMembersIndices,
		Members:                  groupSelectionResult.OperatorsIDs,
		MembersHash:              membersHash,
	}
	tx, err := bc.randomBeacon.SubmitDkgResult(
		result,
	)
	logger.Debugf("SubmitDKGResult tx %s", tx)
	return err

}

func (bc *BeaconChain) OnDKGResultSubmitted(
	handler func(event *event.DKGResultSubmitted),
) subscription.EventSubscription {
	onEvent := func(
		resultHash [32]byte,
		seed *big.Int,
		result abi.BeaconDkgResult,
		blockNumber uint64,
	) {
		handler(&event.DKGResultSubmitted{
			Seed:        seed,
			ResultHash:  resultHash,
			Result:      &result,
			BlockNumber: blockNumber,
		})
	}
	return bc.randomBeacon.DkgResultSubmittedEvent(nil, nil, nil).OnEvent(onEvent)

}

func (bc *BeaconChain) ApproveDKGResult(result *abi.BeaconDkgResult) error {

	gasEstimate, err := bc.randomBeacon.ApproveDkgResultGasEstimate(*result)
	if err != nil {
		return err
	}

	// The original estimate for this contract call turned out to be too low.
	// Here we add a 20% margin to overcome the gas problems.
	gasEstimateWithMargin := float64(gasEstimate) * float64(1.2)

	_, err = bc.randomBeacon.ApproveDkgResult(
		*result,
		ethutil.TransactionOptions{
			GasLimit: uint64(gasEstimateWithMargin),
		},
	)

	return err
}

func (bc *BeaconChain) OnDKGResultApproved(
	handler func(event *event.DKGResultApproved),
) subscription.EventSubscription {
	onEvent := func(
		resultHash [32]byte,
		approver common.Address,
		blockNumber uint64,
	) {
		handler(&event.DKGResultApproved{
			ResultHash:  resultHash,
			Approver:    approver.Hex(),
			BlockNumber: blockNumber,
		})
	}

	return bc.randomBeacon.DkgResultApprovedEvent(nil, nil, nil).OnEvent(onEvent)
}

// CalculateDKGResultHash calculates Keccak-256 hash of the DKG result. Operation
// is performed off-chain.
//
// It first encodes the result using solidity ABI and then calculates Keccak-256
// hash over it. This corresponds to the DKG result hash calculation on-chain.
// Hashes calculated off-chain and on-chain must always match.
func (bc *BeaconChain) CalculateDKGResultHash(
	dkgResult *beaconchain.DKGResult,
) (beaconchain.DKGResultHash, error) {
	// Encode DKG result to the format matched with Solidity keccak256(abi.encodePacked(...))
	hash := crypto.Keccak256(dkgResult.GroupPublicKey, dkgResult.Misbehaved)
	return beaconchain.DKGResultHashFromBytes(hash)
}

// IsRecognized checks whether the given operator is recognized by the BeaconChain
// as eligible to join the network. If the operator has a stake delegation or
// had a stake delegation in the past, it will be recognized.
func (bc *BeaconChain) IsRecognized(operatorPublicKey *operator.PublicKey) (bool, error) {
	operatorAddress, err := operatorPublicKeyToChainAddress(operatorPublicKey)
	if err != nil {
		return false, fmt.Errorf(
			"cannot convert from operator key to chain address: [%v]",
			err,
		)
	}

	stakingProvider, err := bc.randomBeacon.OperatorToStakingProvider(
		operatorAddress,
	)
	if err != nil {
		return false, fmt.Errorf(
			"failed to map operator [%v] to a staking provider: [%v]",
			operatorAddress,
			err,
		)
	}

	if (stakingProvider == common.Address{}) {
		return false, nil
	}

	// Check if the staking provider has an owner. This check ensures that there
	// is/was a stake delegation for the given staking provider.
	_, _, _, hasStakeDelegation, err := bc.baseChain.RolesOf(
		chain.Address(stakingProvider.Hex()),
	)
	if err != nil {
		return false, fmt.Errorf(
			"failed to check stake delegation for staking provider [%v]: [%v]",
			stakingProvider,
			err,
		)
	}

	if !hasStakeDelegation {
		return false, nil
	}

	return true, nil
}

func (bc *BeaconChain) GetGroupByID(
	groupId uint64,
) ([]byte, error) {
	groupData, err := bc.randomBeacon.GetGroup(groupId)
	if err != nil {
		logger.Errorf("error GetGroup [%w]", err)
		return nil, err
	}
	return groupData.GroupPubKey, nil
}

func (bc *BeaconChain) GroupCreationParameters() (*beaconchain.DKGParameters, error) {
	parameters, err := bc.randomBeacon.GroupCreationParameters()
	if err != nil {
		return nil, err
	}

	return &beaconchain.DKGParameters{
		SubmissionTimeoutBlocks:       parameters.DkgResultSubmissionTimeout.Uint64(),
		ChallengePeriodBlocks:         parameters.DkgResultChallengePeriodLength.Uint64(),
		ApprovePrecedencePeriodBlocks: parameters.DkgSubmitterPrecedencePeriodLength.Uint64(),
	}, nil
}

func (bc *BeaconChain) SubmitRelayEntry(
	entry []byte,
) error {

	tx, err := bc.randomBeacon.SubmitRelayEntry0(
		entry,
	)
	logger.Debugf("SubmitRelayEntry0 tx %s", tx)
	return err
}

func (bc *BeaconChain) SubmitRelayEntryAfterTimeout(
	entry []byte, operatingGroupMembersIDs []group.MemberIndex,
) error {
	groupMembers := make([]uint32, len(operatingGroupMembersIDs))
	for i, memberIndex := range operatingGroupMembersIDs {
		groupMembers[i] = uint32(memberIndex)
	}
	tx, err := bc.randomBeacon.SubmitRelayEntry(
		entry, groupMembers,
	)
	logger.Debugf("SubmitRelayEntry tx %s", tx)
	return err
}

func (bc *BeaconChain) OnRelayEntrySubmitted(
	handler func(entry *event.RelayEntrySubmitted),
) subscription.EventSubscription {
	onEvent := func(
		RequestId *big.Int,
		Submitter common.Address,
		Entry []byte,
		blockNumber uint64,
	) {

		handler(&event.RelayEntrySubmitted{
			BlockNumber: blockNumber,
		})
	}
	return bc.randomBeacon.RelayEntrySubmittedEvent(nil, nil).OnEvent(onEvent)
}

func (bc *BeaconChain) OnRelayEntryRequested(
	handler func(request *event.RelayEntryRequested),
) subscription.EventSubscription {
	onEvent := func(
		requestId *big.Int,
		groupId uint64,
		previousEntry []byte,
		blockNumber uint64,
	) {
		handler(&event.RelayEntryRequested{
			RequestId:     requestId,
			GroupId:       groupId,
			PreviousEntry: previousEntry,
			BlockNumber:   blockNumber,
		})
	}

	return bc.randomBeacon.RelayEntryRequestedEvent(nil, nil).OnEvent(onEvent)
}

// TODO: Implement a real ReportRelayEntryTimeout function.
func (bc *BeaconChain) ReportRelayEntryTimeout() error {
	return errNotImplemented
}

// TODO: Implement a real IsEntryInProgress function.
func (bc *BeaconChain) IsEntryInProgress() (bool, error) {
	return bc.randomBeacon.IsRelayRequestInProgress()
}

func (bc *BeaconChain) CurrentRequestData() (uint64, []byte, uint64, error) {
	blockCounter, _ := bc.BlockCounter()
	currentBlock, err := blockCounter.CurrentBlock()
	if err != nil {
		logger.Errorf("error getting current block [%w]", err)
		return 0, nil, 0, err
	}
	startBlock := currentBlock - 5000
	endBlock := currentBlock
	events, err := bc.randomBeacon.PastRelayEntryRequestedEvents(startBlock, &endBlock, nil)
	if err != nil {
		logger.Errorf("Failed to filter RelayEntryRequested events: [%v]", err)
		return 0, nil, 0, err
	}

	if len(events) > 0 {
		lastEvent := events[len(events)-1]
		return lastEvent.GroupId, lastEvent.PreviousEntry, lastEvent.Raw.BlockNumber, nil

	} else {
		logger.Debugf("No RelayEntryRequested events found.")
		return 0, nil, 0, fmt.Errorf("no RelayEntryRequested events found")
	}
}

// TODO: Implement a real CurrentRequestStartBlock function.
func (bc *BeaconChain) CurrentRequestStartBlock() (*big.Int, error) {
	return nil, errNotImplemented
}

// TODO: Implement a real CurrentRequestPreviousEntry function.
func (bc *BeaconChain) CurrentRequestPreviousEntry() ([]byte, error) {
	return nil, errNotImplemented
}

// TODO: Implement a real CurrentRequestGroupPublicKey function.
func (bc *BeaconChain) CurrentRequestGroupPublicKey() ([]byte, error) {
	return nil, errNotImplemented
}
