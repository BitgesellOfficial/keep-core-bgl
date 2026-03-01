package signer

import (
	"fmt"
	"github.com/keep-network/keep-core/pkg/beacon/registry/gen/pb"
	"github.com/keep-network/keep-core/pkg/chain"
	"google.golang.org/protobuf/proto"
	"math/big"

	bn256 "github.com/ethereum/go-ethereum/crypto/bn256/cloudflare"
	"github.com/keep-network/keep-core/pkg/altbn128"
	"github.com/keep-network/keep-core/pkg/bls"
	"github.com/keep-network/keep-core/pkg/protocol/group"
)

// ThresholdSigner is created from GJKR group Member when DKG protocol completed
// successfully and each group member is ready to sign. ThresholdSigner contains
// its own private key share of group public key that should never be publicly
// revealed. It also contains group's public key and ID of GJKR Member
// represented by this ThresholdSigner instance.
type ThresholdSigner struct {
	memberIndex          group.MemberIndex
	groupPublicKey       *bn256.G2
	groupPrivateKeyShare *big.Int
	groupPublicKeyShares map[group.MemberIndex]*bn256.G2
	groupOperators       []chain.Address
}

// NewThresholdSigner returns a new ThresholdSigner
func NewThresholdSigner(
	memberIndex group.MemberIndex,
	groupPublicKey *bn256.G2,
	groupPrivateKeyShare *big.Int,
	groupPublicKeyShares map[group.MemberIndex]*bn256.G2,
	groupOperators []chain.Address,
) *ThresholdSigner {
	return &ThresholdSigner{
		memberIndex:          memberIndex,
		groupPublicKey:       groupPublicKey,
		groupPrivateKeyShare: groupPrivateKeyShare,
		groupPublicKeyShares: groupPublicKeyShares,
		groupOperators:       groupOperators,
	}
}

// MemberID returns GJKR MemberID represented by this ThresholdSigner.
func (ts *ThresholdSigner) MemberID() group.MemberIndex {
	return ts.memberIndex
}

// GroupPublicKeyBytes returns group public key bytes in an uncompressed form.
func (ts *ThresholdSigner) GroupPublicKeyBytes() []byte {
	return ts.groupPublicKey.Marshal()
}

// GroupPublicKeyBytesCompressed returns group public key bytes in a compressed
// form.
func (ts *ThresholdSigner) GroupPublicKeyBytesCompressed() []byte {
	altbn128GroupPublicKey := altbn128.G2Point{G2: ts.groupPublicKey}
	return altbn128GroupPublicKey.Compress()
}

// Marshal converts ThresholdSigner to byte array.
func (ts *ThresholdSigner) Marshal() ([]byte, error) {
	return proto.Marshal(&pb.ThresholdSigner{
		MemberIndex:          uint32(ts.memberIndex),
		GroupPublicKey:       ts.groupPublicKey.Marshal(),
		GroupPrivateKeyShare: ts.groupPrivateKeyShare.String(),
		GroupPublicKeyShares: marshalGroupPublicKeyShares(ts.groupPublicKeyShares),
		GroupOperators:       marshalGroupOperators(ts.groupOperators),
	})
}

func marshalGroupPublicKeyShares(
	shares map[group.MemberIndex]*bn256.G2,
) map[uint32][]byte {
	marshalled := make(map[uint32][]byte, len(shares))

	for id, share := range shares {
		marshalled[uint32(id)] = share.Marshal()
	}

	return marshalled
}

func marshalGroupOperators(groupOperators []chain.Address) []string {
	marshalled := make([]string, len(groupOperators))

	for index := range marshalled {
		marshalled[index] = groupOperators[index].String()
	}

	return marshalled
}

// Unmarshal converts a byte array back to ThresholdSigner.
func (ts *ThresholdSigner) Unmarshal(bytes []byte) error {
	pbThresholdSigner := pb.ThresholdSigner{}
	if err := proto.Unmarshal(bytes, &pbThresholdSigner); err != nil {
		return err
	}

	groupPublicKey := new(bn256.G2)
	_, err := groupPublicKey.Unmarshal(pbThresholdSigner.GroupPublicKey)
	if err != nil {
		return err
	}

	privateKeyShare := new(big.Int)
	privateKeyShare, ok := privateKeyShare.SetString(pbThresholdSigner.GroupPrivateKeyShare, 10)
	if !ok {
		return fmt.Errorf("error occurred while converting a private key share to string")
	}

	groupPublicKeyShares, err := unmarshalGroupPublicKeyShares(
		pbThresholdSigner.GroupPublicKeyShares,
	)
	if err != nil {
		return err
	}

	ts.memberIndex = group.MemberIndex(pbThresholdSigner.MemberIndex)
	ts.groupPublicKey = groupPublicKey
	ts.groupPrivateKeyShare = privateKeyShare
	ts.groupPublicKeyShares = groupPublicKeyShares
	ts.groupOperators = unmarshalGroupOperators(pbThresholdSigner.GetGroupOperators())

	return nil
}

func unmarshalGroupPublicKeyShares(
	shares map[uint32][]byte,
) (map[group.MemberIndex]*bn256.G2, error) {
	var unmarshalled = make(map[group.MemberIndex]*bn256.G2, len(shares))

	for memberID, shareBytes := range shares {
		share := new(bn256.G2)
		_, err := share.Unmarshal(shareBytes)
		if err != nil {
			return nil, fmt.Errorf("could not unmarshal share [%v]", err)
		}

		unmarshalled[group.MemberIndex(memberID)] = share
	}

	return unmarshalled, nil
}

func unmarshalGroupOperators(groupOperators []string) []chain.Address {
	unmarshalled := make([]chain.Address, len(groupOperators))

	for index := range unmarshalled {
		unmarshalled[index] = chain.Address(groupOperators[index])
	}

	return unmarshalled
}

// CalculateSignatureShare takes the message and calculates signer's signature
// share over that message.
func (ts *ThresholdSigner) CalculateSignatureShare(message *bn256.G1) *bn256.G1 {
	return bls.SignG1(ts.groupPrivateKeyShare, message)
}

// CompleteSignature accepts signature shares from all group threshold signers
// and produces a final group signature from them. Input slice should contain
// signature of the current signer as well. We parameterize the threshold (number
// of honest members we require), as we recover a threshold signature, not an
// aggregate signature (one which would require all members).
func (ts *ThresholdSigner) CompleteSignature(
	signatureShares []*bls.SignatureShare,
	honestThreshold int,
) (*bn256.G1, error) {
	return bls.RecoverSignature(signatureShares, honestThreshold)
}

// GroupPublicKeyShares returns group public key shares for each
// individual member of the group.
func (ts *ThresholdSigner) GroupPublicKeyShares() map[group.MemberIndex]*bn256.G2 {
	return ts.groupPublicKeyShares
}

// GroupOperators returns operators being members of the group.
func (ts *ThresholdSigner) GroupOperators() []chain.Address {
	return ts.groupOperators
}
