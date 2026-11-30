// File metadata (manifest mirror):
// Purpose: 实现 `ContractSigningParty`, `ContractSigningCheckInput`, `ManualSigningComparison`, `ContractSigningCheckResult` 等 Store 数据结构与事务操作，按租户和组织范围读写或校验持久状态。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-01
// Updated: 2026-11-30
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"time"
)

const (
	clmRouteRegisterSigning    = "clm.register_signing"
	clmRouteCreateSupplement   = "clm.create_supplement"
	clmEventSigningRegistered  = "contract.signing_registered.v1"
	clmEventSupplementCreated  = "contract.supplement_created.v1"
	clmSigningComparisonMethod = "structured_signed_terms/v1"
	clmSigningComparisonScope  = "all_structured_business_fields_and_restricted_fields"
)

type ContractSigningParty struct {
	Role string `json:"role"`
	Name string `json:"name"`
}

type ContractSigningCheckInput struct {
	ContractID          string                  `json:"-"`
	BaselineRevisionID  string                  `json:"baseline_revision_id"`
	SignedEvidence      MaterialRef             `json:"signed_evidence"`
	SignedContent       DraftContent            `json:"signed_content"`
	ManualComparison    ManualSigningComparison `json:"manual_comparison"`
	LegacyApprovalBasis string                  `json:"legacy_approval_basis,omitempty"`
}

// ManualSigningComparison is an explicit human attestation that the listed
// structured transcription was checked against this exact source digest and
// immutable approved revision. It is not an OCR or signature verification.
type ManualSigningComparison struct {
	Confirmed            bool   `json:"confirmed"`
	SignedMaterialDigest string `json:"signed_material_digest"`
	ContractRevisionID   string `json:"contract_revision_id"`
	Scope                string `json:"scope"`
}

type ContractSigningCheckResult struct {
	ContractID         string                            `json:"contract_id"`
	BaselineRevisionID string                            `json:"baseline_revision_id"`
	ComparisonMethod   string                            `json:"comparison_method"`
	ComparisonResult   string                            `json:"comparison_result"`
	CanRegister        bool                              `json:"can_register"`
	VerificationStatus string                            `json:"verification_status"`
	ApprovalStatus     string                            `json:"approval_status"`
	Fields             []ContractVersionFieldChange      `json:"fields"`
	RestrictedFields   []ContractVersionRestrictedChange `json:"restricted_fields"`
	Warnings           []string                          `json:"warnings"`
}

type ContractSigningRegistrationInput struct {
	ContractID              string                  `json:"-"`
	ExpectedRowVersion      int64                   `json:"expected_row_version"`
	BaselineRevisionID      string                  `json:"baseline_revision_id"`
	SigningDate             string                  `json:"signing_date"`
	SignedEvidence          MaterialRef             `json:"signed_evidence"`
	SignedContent           DraftContent            `json:"signed_content"`
	ManualComparison        ManualSigningComparison `json:"manual_comparison"`
	LegacyApprovalBasis     string                  `json:"legacy_approval_basis,omitempty"`
	Parties                 []ContractSigningParty  `json:"parties"`
	SignatureEvidenceStatus string                  `json:"signature_evidence_status,omitempty"`
	SignatureEvidenceRef    string                  `json:"signature_evidence_ref,omitempty"`
	IdempotencyKey          string                  `json:"-"`
}

type ContractSigningRegistration struct {
	RegistrationID          string                  `json:"registration_id"`
	ContractID              string                  `json:"contract_id"`
	ContractRevisionID      string                  `json:"contract_revision_id"`
	SigningDate             string                  `json:"signing_date"`
	SignedMaterial          ContractVersionMaterial `json:"signed_material"`
	Parties                 []ContractSigningParty  `json:"parties"`
	SignatureEvidenceStatus string                  `json:"signature_evidence_status"`
	SignatureEvidenceRef    string                  `json:"signature_evidence_ref,omitempty"`
	ApprovalBasis           string                  `json:"approval_basis"`
	ApprovalBasisNote       string                  `json:"approval_basis_note,omitempty"`
	ApprovalEvidenceStatus  string                  `json:"approval_evidence_status"`
	ApprovalRoundID         *string                 `json:"approval_round_id"`
	ComparisonMethod        string                  `json:"comparison_method"`
	ComparisonResult        string                  `json:"comparison_result"`
	VerificationStatus      string                  `json:"verification_status"`
	ComparisonConfirmedBy   string                  `json:"comparison_confirmed_by"`
	ComparisonConfirmedAt   time.Time               `json:"comparison_confirmed_at"`
	ComparisonScope         string                  `json:"comparison_scope"`
	Warnings                []string                `json:"warnings"`
	RegisteredBy            string                  `json:"registered_by"`
	RegisteredAt            time.Time               `json:"registered_at"`
	ContractState           string                  `json:"contract_state,omitempty"`
	RowVersion              int64                   `json:"row_version,omitempty"`
}

type ContractSigningRegistrationList struct {
	Items []ContractSigningRegistration `json:"items"`
}

type CreateContractSupplementInput struct {
	ParentContractID   string       `json:"-"`
	ExpectedRowVersion int64        `json:"expected_row_version"`
	ParentRevisionID   string       `json:"parent_revision_id"`
	RelationType       string       `json:"relation_type"`
	Reason             string       `json:"reason"`
	Draft              DraftContent `json:"draft"`
	IdempotencyKey     string       `json:"-"`
}

type ContractSupplement struct {
	ParentContractID     string    `json:"parent_contract_id"`
	SupplementContractID string    `json:"supplement_contract_id"`
	ParentRevisionID     string    `json:"parent_revision_id"`
	RelationType         string    `json:"relation_type"`
	Reason               string    `json:"reason"`
	LinkedBy             string    `json:"linked_by"`
	LinkedAt             time.Time `json:"linked_at"`
	ContractState        string    `json:"contract_state"`
	SigningDate          *string   `json:"signing_date,omitempty"`
}

type ContractSupplementResult struct {
	Supplement ContractSupplement `json:"supplement"`
	Contract   ContractDetail     `json:"contract"`
}

type ContractSupplementList struct {
	Parent *ContractSupplement  `json:"parent,omitempty"`
	Items  []ContractSupplement `json:"items"`
}
