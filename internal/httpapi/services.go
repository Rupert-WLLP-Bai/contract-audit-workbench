// File metadata (manifest mirror):
// Purpose: ServiceHandler exposes only the operations owned by one process. Each request still passes the ordinary session and resource authorization in Handler. Related `httpapi` operations include ServiceHandler, validateServiceHandlerConfig, configureExperienceDelivery, buildServiceHandler.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r10
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"contractaudit/internal/operationauthority"
	"contractaudit/internal/store"
)

// ServiceHandler exposes only the operations owned by one process. Each request
// still passes the ordinary session and resource authorization in Handler.
func ServiceHandler(st *store.Store, opt Options, role, credential string) (http.Handler, error) {
	if err := validateServiceHandlerConfig(role, credential, opt); err != nil {
		return nil, err
	}
	if secret := opt.ClauseOriginalCredential; secret != "" {
		if role != "document" || len(secret) < 32 || strings.TrimSpace(secret) != secret || subtle.ConstantTimeCompare([]byte(secret), []byte(credential)) == 1 {
			return nil, errors.New("clause original reader requires a private Document credential distinct from the gateway")
		}
	}
	if err := configureExperienceDelivery(role, credential, &opt); err != nil {
		return nil, err
	}
	if err := validatePaymentReceiptSources(role, credential, &opt); err != nil {
		return nil, err
	}
	if err := validateAssetReceiptSources(role, credential, &opt); err != nil {
		return nil, err
	}
	if err := validateContractSources(role, credential, &opt); err != nil {
		return nil, err
	}
	if err := validateDocumentIntakeAuthority(role, credential, opt); err != nil {
		return nil, err
	}
	if err := validateToolClaimAuthority(role, credential, opt); err != nil {
		return nil, err
	}
	if secret := opt.ModelAuthorityCredential; secret != "" {
		if role != "core" || len(secret) < 32 || strings.TrimSpace(secret) != secret || secret == credential || secret == opt.ExperienceWorkerCredential || secret == opt.ToolClaimAuthorityCredential || secret == opt.DocumentIntakeCredential {
			return nil, errors.New("Model authority requires a distinct private Core/Model credential")
		}
		for _, source := range opt.PaymentReceiptSources {
			if secret == source.Secret {
				return nil, errors.New("Model authority credential must be action-specific")
			}
		}
		for _, source := range opt.AssetReceiptSources {
			if secret == source.Secret {
				return nil, errors.New("Model authority credential must be action-specific")
			}
		}
		for _, source := range opt.ContractSourceCredentials {
			if secret == source.Secret {
				return nil, errors.New("Model authority credential must be action-specific")
			}
		}
	}
	return buildServiceHandler(st, opt, role, credential), nil
}

func validateDocumentIntakeAuthority(role, gatewayCredential string, opt Options) error {
	if opt.DocumentIntakeCredential == "" {
		return nil
	}
	if role != "core" || len(opt.DocumentIntakeCredential) < 32 ||
		opt.DocumentIntakeCredential == gatewayCredential || opt.DocumentIntakeCredential == opt.ExperienceWorkerCredential {
		return errors.New("Document intake authority requires a private Core-only credential distinct from gateway and worker credentials")
	}
	return nil
}

func validateToolClaimAuthority(role, gatewayCredential string, opt Options) error {
	secret := opt.ToolClaimAuthorityCredential
	if secret == "" {
		return nil
	}
	if role != "core" || len(secret) < 32 || strings.TrimSpace(secret) != secret ||
		secret == gatewayCredential || secret == opt.ExperienceWorkerCredential || secret == opt.DocumentIntakeCredential {
		return errors.New("Tool claim authority requires a private Core-only credential distinct from every service credential")
	}
	for _, source := range opt.PaymentReceiptSources {
		if secret == source.Secret {
			return errors.New("Tool claim authority credential must be action-specific")
		}
	}
	for _, source := range opt.AssetReceiptSources {
		if secret == source.Secret {
			return errors.New("Tool claim authority credential must be action-specific")
		}
	}
	for _, source := range opt.ContractSourceCredentials {
		if secret == source.Secret {
			return errors.New("Tool claim authority credential must be action-specific")
		}
	}
	return nil
}

func validateAssetReceiptSources(role, gatewayCredential string, opt *Options) error {
	if len(opt.AssetReceiptSources) == 0 {
		return nil
	}
	if role != "core" {
		return errors.New("asset receipt sources are accepted only by Core")
	}
	if err := validateAssetReceiptSourceCredentials(opt.AssetReceiptSources); err != nil {
		return err
	}
	for _, asset := range opt.AssetReceiptSources {
		if subtle.ConstantTimeCompare([]byte(asset.Secret), []byte(gatewayCredential)) == 1 || asset.Secret == opt.ExperienceWorkerCredential {
			return errors.New("asset receipt credentials must be private and action-specific")
		}
		for _, payment := range opt.PaymentReceiptSources {
			if asset.KeyID == payment.KeyID || subtle.ConstantTimeCompare([]byte(asset.Secret), []byte(payment.Secret)) == 1 {
				return errors.New("payment and asset receipt credentials must use distinct action-specific keys")
			}
		}
	}
	return nil
}

func validatePaymentReceiptSources(role, gatewayCredential string, opt *Options) error {
	if len(opt.PaymentReceiptSources) == 0 {
		return nil
	}
	if role != "core" {
		return errors.New("payment receipt sources are accepted only by Core")
	}
	seenKeyID, seenSecret := map[string]bool{}, map[string]bool{}
	for _, source := range opt.PaymentReceiptSources {
		if !validSignedSourceID(source.TenantID) || !validSignedSourceID(source.SourceID) || !validSignedSourceID(source.KeyID) || len(source.Secret) < 32 || strings.TrimSpace(source.Secret) != source.Secret || subtle.ConstantTimeCompare([]byte(source.Secret), []byte(gatewayCredential)) == 1 || source.Secret == opt.ExperienceWorkerCredential {
			return errors.New("payment receipt source configuration is invalid")
		}
		if seenKeyID[source.KeyID] || seenSecret[source.Secret] {
			return errors.New("payment receipt source mapping is ambiguous")
		}
		seenKeyID[source.KeyID], seenSecret[source.Secret] = true, true
	}
	return nil
}

func validateServiceHandlerConfig(role, credential string, opt Options) error {
	if role != "core" && role != "document" && role != "execution" {
		return errors.New("unknown HTTP service role")
	}
	if len(credential) < 32 {
		return errors.New("a private service credential of at least 32 bytes is required")
	}
	if !opt.Durable {
		return errors.New("independent HTTP services require durable execution")
	}
	return nil
}

func configureExperienceDelivery(role, credential string, opt *Options) error {
	workerCredential := opt.ExperienceWorkerCredential
	if role != "core" || workerCredential == "" {
		return nil
	}
	if len(workerCredential) < 32 || subtle.ConstantTimeCompare([]byte(workerCredential), []byte(credential)) == 1 {
		return errors.New("experience worker credential must be private and distinct from the gateway credential")
	}
	opt.experienceDeliveryEnabled = true
	return nil
}

func buildServiceHandler(st *store.Store, opt Options, role, credential string) http.Handler {
	api := Handler(st, opt)
	mux := http.NewServeMux()
	MountHealth(mux, st.Ready)
	if opt.experienceDeliveryEnabled {
		mux.HandleFunc("/internal/v1/experience-results", experienceResultHandler(st, opt.ExperienceWorkerCredential))
	}
	if role == "core" && opt.DocumentIntakeCredential != "" {
		mux.HandleFunc("/internal/v1/document/intake-authority", documentIntakeAuthorityHandler(st, opt.DocumentIntakeCredential))
	}
	if role == "core" {
		mux.HandleFunc(operationauthority.SessionAuthorityPath, coreSessionAuthorityHandler(st))
		mux.HandleFunc("/internal/v1/session-operation-ticket", sessionOperationTicketHandler(st))
		if opt.DocumentIntakeCredential != "" {
			mux.HandleFunc("/internal/v1/document/operation-ticket", documentOperationTicketHandler(st, opt.DocumentIntakeCredential))
			mux.HandleFunc("/internal/v1/document/templates", documentTemplatesHandler(st, opt.DocumentIntakeCredential))
		}
		for _, entry := range []struct{ caller, secret string }{{"worker", opt.ExperienceWorkerCredential}, {"document", opt.DocumentIntakeCredential}, {"model", opt.ModelAuthorityCredential}} {
			if entry.secret != "" {
				mux.HandleFunc("/internal/v1/"+entry.caller+"/operation-authority", operationAuthorityHandler(st, entry.secret, entry.caller))
			}
		}

		if opt.ExperienceWorkerCredential != "" {
			mux.HandleFunc("/internal/v1/worker/claim-authority", claimAuthorityHandler(st, opt.ExperienceWorkerCredential, "worker_start"))
			mux.HandleFunc("/internal/v1/worker/reminder-claim", reminderClaimHandler(st, opt.ExperienceWorkerCredential))
		}
		if opt.ToolClaimAuthorityCredential != "" {
			mux.HandleFunc("/internal/v1/tool/claim-authority", claimAuthorityHandler(st, opt.ToolClaimAuthorityCredential, "tool_read"))
		}
	}
	if len(opt.PaymentReceiptSources) > 0 {
		mux.Handle(paymentReceiptPath, paymentReceiptHandler(st, opt.PaymentReceiptSources))
	}
	if len(opt.AssetReceiptSources) > 0 {
		mux.Handle(assetReceiptPath, assetReceiptHandler(st, opt.AssetReceiptSources))
	}
	if len(opt.ContractSourceCredentials) > 0 {
		mux.Handle(contractSourceObservationPath, contractSourceObservationHandler(st, opt.ContractSourceCredentials))
	}
	mux.Handle("/", serviceRequestHandler(api, role, credential, opt.ClauseOriginalCredential))
	return mux
}

func validateContractSources(role, gatewayCredential string, opt *Options) error {
	if len(opt.ContractSourceCredentials) == 0 {
		return nil
	}
	if role != "core" {
		return errors.New("contract source credentials are accepted only by Core")
	}
	if err := validateContractSourceCredentials(opt.ContractSourceCredentials); err != nil {
		return err
	}
	for _, source := range opt.ContractSourceCredentials {
		if subtle.ConstantTimeCompare([]byte(source.Secret), []byte(gatewayCredential)) == 1 || subtle.ConstantTimeCompare([]byte(source.Secret), []byte(opt.ExperienceWorkerCredential)) == 1 {
			return errors.New("contract source credentials must be private and action-specific")
		}
		for _, payment := range opt.PaymentReceiptSources {
			if source.KeyID == payment.KeyID || subtle.ConstantTimeCompare([]byte(source.Secret), []byte(payment.Secret)) == 1 {
				return errors.New("contract source and payment receipt credentials must use distinct action-specific keys")
			}
		}
		for _, asset := range opt.AssetReceiptSources {
			if source.KeyID == asset.KeyID || subtle.ConstantTimeCompare([]byte(source.Secret), []byte(asset.Secret)) == 1 {
				return errors.New("contract source and asset receipt credentials must use distinct action-specific keys")
			}
		}
	}
	return nil
}

func serviceRequestHandler(api http.Handler, role, credential, clauseOriginalCredential string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !OperationOwnedBy(role, r.Method, r.URL.EscapedPath()) {
			http.NotFound(w, r)
			return
		}
		values := r.Header.Values("X-Contract-Service-Key")
		valid := len(values) == 1 && subtle.ConstantTimeCompare([]byte(values[0]), []byte(credential)) == 1
		if !valid && len(values) == 1 && role == "document" && clauseOriginalCredential != "" && r.Method == http.MethodGet && r.URL.RawQuery == "" {
			segments, ok := RouteSegments(r.URL.EscapedPath())
			valid = ok && len(segments) == 6 && segments[0] == "api" && segments[1] == "cases" && segments[3] == "documents" && segments[5] == "original" && subtle.ConstantTimeCompare([]byte(values[0]), []byte(clauseOriginalCredential)) == 1
		}
		if !valid {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "service authentication required", "code": "service_unauthenticated"})
			return
		}
		api.ServeHTTP(w, r)
	})
}
