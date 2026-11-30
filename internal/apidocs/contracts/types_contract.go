// File metadata (manifest mirror):
// Purpose: Defines HTTP wire schemas for contracts, drafts, payment/delivery/acceptance terms, signing, supplements, versions, and asset handover.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package contracts

type ContractLedgerFilter struct {
	Text               string `json:"text,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Supplier_name      string `json:"supplier_name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Department_id      string `json:"department_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Contract_state     string `json:"contract_state,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"ready_to_sign\",\"registered\",\"performing\",\"closed\",\"terminated\",\"external_observed\"]}"`
	Workflow_state     string `json:"workflow_state,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"not_started\",\"in_review\",\"external_observed\"]}"`
	Authority_mode     string `json:"authority_mode,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"native\",\"external\"]}"`
	Validity_state     string `json:"validity_state,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"active\",\"voided\"]}"`
	Project_type       string `json:"project_type,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Procurement_method string `json:"procurement_method,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Amount_min         string `json:"amount_min,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Amount_max         string `json:"amount_max,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Signing_date_from  string `json:"signing_date_from,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Signing_date_to    string `json:"signing_date_to,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Created_from       string `json:"created_from,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Created_to         string `json:"created_to,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractLedgerItem struct {
	Contract_id        string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Authority_mode     string `json:"authority_mode" openapi:"{\"type\":\"string\",\"enum\":[\"native\",\"external\"]}"`
	Name               string `json:"name" openapi:"{\"type\":\"string\"}"`
	Number             any    `json:"number" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Amount             any    `json:"amount" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Currency           any    `json:"currency" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Contract_state     string `json:"contract_state" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"ready_to_sign\",\"registered\",\"performing\",\"closed\",\"terminated\",\"external_observed\"]}"`
	Workflow_state     string `json:"workflow_state" openapi:"{\"type\":\"string\",\"enum\":[\"not_started\",\"in_review\",\"external_observed\"]}"`
	Supplier_name      any    `json:"supplier_name,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Department_id      any    `json:"department_id,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Project_type       any    `json:"project_type,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Procurement_method any    `json:"procurement_method,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Signing_date       any    `json:"signing_date,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Source_system      any    `json:"source_system,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Owner_org_id       string `json:"owner_org_id" openapi:"{\"type\":\"string\"}"`
	Row_version        int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Created_at         string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at         string `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractLedgerPage struct {
	Items       []ContractLedgerItem `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractLedgerItem\"}"`
	Next_cursor any                  `json:"next_cursor" openapi:"{\"type\":[\"string\",\"null\"],\"maxLength\":2048}"`
	Has_more    bool                 `json:"has_more" openapi:"{\"type\":\"boolean\"}"`
}

type ContractSavedView struct {
	View_id     string               `json:"view_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Name        string               `json:"name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":60}"`
	Filter      ContractLedgerFilter `json:"filter" openapi:"{\"$ref\":\"#/components/schemas/ContractLedgerFilter\"}"`
	Columns     []string             `json:"columns" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"type\":\"string\",\"enum\":[\"contract_number\",\"contract_name\",\"authority_mode\",\"supplier_name\",\"amount\",\"currency\",\"department_id\",\"project_type\",\"procurement_method\",\"contract_state\",\"workflow_state\",\"signing_date\",\"source_system\",\"created_at\",\"updated_at\"]}"`
	Row_version int64                `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Created_at  string               `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at  string               `json:"updated_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractSavedViewList struct {
	Items []ContractSavedView `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSavedView\"}"`
}

type ContractSavedViewRequest struct {
	Name    string               `json:"name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":60}"`
	Filter  ContractLedgerFilter `json:"filter,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ContractLedgerFilter\"}"`
	Columns []string             `json:"columns,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"type\":\"string\",\"enum\":[\"contract_number\",\"contract_name\",\"authority_mode\",\"supplier_name\",\"amount\",\"currency\",\"department_id\",\"project_type\",\"procurement_method\",\"contract_state\",\"workflow_state\",\"signing_date\",\"source_system\",\"created_at\",\"updated_at\"]}"`
}

type ContractSavedViewReplaceRequest struct {
	Expected_row_version int64                `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Name                 string               `json:"name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":60}"`
	Filter               ContractLedgerFilter `json:"filter,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ContractLedgerFilter\"}"`
	Columns              []string             `json:"columns,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"type\":\"string\",\"enum\":[\"contract_number\",\"contract_name\",\"authority_mode\",\"supplier_name\",\"amount\",\"currency\",\"department_id\",\"project_type\",\"procurement_method\",\"contract_state\",\"workflow_state\",\"signing_date\",\"source_system\",\"created_at\",\"updated_at\"]}"`
}

type ContractSavedViewDeleteResult struct {
	Deleted bool `json:"deleted" openapi:"{\"type\":\"boolean\",\"const\":true}"`
}

type ContractExportRequest struct {
	Filter  ContractLedgerFilter `json:"filter" openapi:"{\"$ref\":\"#/components/schemas/ContractLedgerFilter\"}"`
	Columns []string             `json:"columns,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"type\":\"string\",\"enum\":[\"contract_number\",\"contract_name\",\"authority_mode\",\"supplier_name\",\"amount\",\"currency\",\"department_id\",\"project_type\",\"procurement_method\",\"contract_state\",\"workflow_state\",\"signing_date\",\"source_system\",\"created_at\",\"updated_at\",\"authority_mode_label\",\"authority_mode_code\",\"contract_state_label\",\"contract_state_code\",\"workflow_state_label\",\"workflow_state_code\"]}"`
	Format  string               `json:"format,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"csv\"],\"default\":\"csv\"}"`
}

type ContractExport struct {
	Export_id          string   `json:"export_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	State              string   `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"ready\"]}"`
	Format             string   `json:"format" openapi:"{\"type\":\"string\",\"enum\":[\"csv\"]}"`
	Columns            []string `json:"columns" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"enum\":[\"contract_number\",\"contract_name\",\"authority_mode\",\"supplier_name\",\"amount\",\"currency\",\"department_id\",\"project_type\",\"procurement_method\",\"contract_state\",\"workflow_state\",\"signing_date\",\"source_system\",\"created_at\",\"updated_at\",\"authority_mode_label\",\"authority_mode_code\",\"contract_state_label\",\"contract_state_code\",\"workflow_state_label\",\"workflow_state_code\"]}"`
	Row_count          int64    `json:"row_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Created_at         string   `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Expires_at         string   `json:"expires_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Download_available bool     `json:"download_available" openapi:"{\"type\":\"boolean\",\"description\":\"仅表示冻结导出记录的 expires_at 尚未到期，不表示当前身份仍有下载授权；下载接口会重新解析会话并逐份合同复核读取/导出权限，失败返回 404 且不返回文件。\"}"`
	Replayed           bool     `json:"replayed" openapi:"{\"type\":\"boolean\"}"`
}

type DraftContent struct {
	Contract         ContractBasics        `json:"contract" openapi:"{\"$ref\":\"#/components/schemas/ContractBasics\"}"`
	Buyer            DraftBuyer            `json:"buyer,omitempty" openapi:"{\"$ref\":\"#/components/schemas/DraftBuyer\"}"`
	Supplier         DraftSupplier         `json:"supplier,omitempty" openapi:"{\"$ref\":\"#/components/schemas/DraftSupplier\"}"`
	Items            []DraftItem           `json:"items,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":1000}" openapi_items:"{\"$ref\":\"#/components/schemas/DraftItem\"}"`
	Assets           []DraftAssetPlan      `json:"assets,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":1000}" openapi_items:"{\"$ref\":\"#/components/schemas/DraftAssetPlan\"}"`
	Funding          []DraftFunding        `json:"funding,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":100}" openapi_items:"{\"$ref\":\"#/components/schemas/DraftFunding\"}"`
	Payments         []DraftPaymentPlan    `json:"payments,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":1000}" openapi_items:"{\"$ref\":\"#/components/schemas/DraftPaymentPlan\"}"`
	Delivery_plans   []DraftDeliveryPlan   `json:"delivery_plans,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":1000}" openapi_items:"{\"$ref\":\"#/components/schemas/DraftDeliveryPlan\"}"`
	Acceptance_plans []DraftAcceptancePlan `json:"acceptance_plans,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":1000}" openapi_items:"{\"$ref\":\"#/components/schemas/DraftAcceptancePlan\"}"`
	Materials        []MaterialRef         `json:"materials,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":500}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
}

type ContractBasics struct {
	Project_number              string         `json:"project_number,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Project_type                string         `json:"project_type,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Name                        string         `json:"name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Number                      string         `json:"number,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Classification              string         `json:"classification,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Category                    string         `json:"category,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Grade                       string         `json:"grade,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Drafting_party              string         `json:"drafting_party,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"buyer\",\"supplier\",\"joint\",\"other\"]}"`
	Department_id               string         `json:"department_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Handler_user_id             string         `json:"handler_user_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Handler_contact             string         `json:"handler_contact,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Related_parties             []PartyRef     `json:"related_parties,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":50}" openapi_items:"{\"$ref\":\"#/components/schemas/PartyRef\"}"`
	Amount                      string         `json:"amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\",\"description\":\"合同金额，两位小数的规范十进制字符串。\"}"`
	Currency                    string         `json:"currency,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Z]{3}$\"}"`
	Settlement_mode             string         `json:"settlement_mode,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100,\"description\":\"结算模式声明；固定总价、框架和按量的恒等式由提交校验执行，不由草稿推断。\"}"`
	Prices_include_tax          bool           `json:"prices_include_tax,omitempty" openapi:"{\"type\":\"boolean\",\"description\":\"单价是否含税的声明；未知时留空，不能按不含税处理。\"}"`
	Is_ppp_project              any            `json:"is_ppp_project,omitempty" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Is_ndrc_engineering_project any            `json:"is_ndrc_engineering_project,omitempty" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Is_fixed_asset              any            `json:"is_fixed_asset,omitempty" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Procurement_result_package  ProcurementRef `json:"procurement_result_package,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ProcurementRef\"}"`
	Procurement_method          string         `json:"procurement_method,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Signing_date                string         `json:"signing_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Performance_start_date      string         `json:"performance_start_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Performance_end_date        string         `json:"performance_end_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Performance_location        string         `json:"performance_location,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Business_terms_verified     bool           `json:"business_terms_verified,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Performance_bond_required   any            `json:"performance_bond_required,omitempty" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Remark                      string         `json:"remark,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":4000}"`
}

type DraftBuyer struct {
	Purchasing_unit UnitRef `json:"purchasing_unit,omitempty" openapi:"{\"$ref\":\"#/components/schemas/UnitRef\"}"`
	Contact_name    string  `json:"contact_name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Contact_phone   string  `json:"contact_phone,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
}

type DraftSupplier struct {
	Enterprise_type  string   `json:"enterprise_type,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Name             string   `json:"name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Credit_code      string   `json:"credit_code,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Enterprise_scale string   `json:"enterprise_scale,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Accepting_entity string   `json:"accepting_entity,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Region           string   `json:"region,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Address          string   `json:"address,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Special_nature   []string `json:"special_nature,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":20}" openapi_items:"{\"type\":\"string\",\"maxLength\":100}"`
	Payee_name       string   `json:"payee_name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200,\"description\":\"受限字段：加密存储，按授权明文显示，其他可见者为固定掩码。\"}"`
	Bank_name        string   `json:"bank_name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200,\"description\":\"受限字段：加密存储，按授权明文显示，其他可见者为固定掩码。\"}"`
	Bank_account     string   `json:"bank_account,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":64,\"description\":\"受限字段：保留前导零、加密存储、脱敏展示。\"}"`
	Contact_name     string   `json:"contact_name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Contact_phone    string   `json:"contact_phone,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Tax_identifier   string   `json:"tax_identifier,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100,\"description\":\"受限字段：加密存储，不与信用代码无条件互相覆盖。\"}"`
}

type DraftItem struct {
	Item_id       string      `json:"item_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Name          string      `json:"name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Catalog       string      `json:"catalog,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Brand         string      `json:"brand,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Specification string      `json:"specification,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Attributes    []Attribute `json:"attributes,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":50}" openapi_items:"{\"$ref\":\"#/components/schemas/Attribute\"}"`
	Quantity      string      `json:"quantity,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})\\\\.[0-9]{6}$\"}"`
	Unit          string      `json:"unit,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":40}"`
	Unit_price    string      `json:"unit_price,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,13})\\\\.[0-9]{4}$\"}"`
	Budget_amount string      `json:"budget_amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Line_amount   string      `json:"line_amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Tax_rate      string      `json:"tax_rate,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0\\\\.[0-9]{4}|1\\\\.0000)$\",\"description\":\"税率比例；未知留空，不按零处理。\"}"`
}

type DraftAssetPlan struct {
	Asset_plan_id     string `json:"asset_plan_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_id           string `json:"item_id,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Name              string `json:"name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Code              string `json:"code,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Brand             string `json:"brand,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Specification     string `json:"specification,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Origin            string `json:"origin,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Manufacturer      string `json:"manufacturer,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Quantity          string `json:"quantity,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})\\\\.[0-9]{6}$\"}"`
	Unit_price        string `json:"unit_price,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,13})\\\\.[0-9]{4}$\"}"`
	Department_code   string `json:"department_code,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Department_name   string `json:"department_name,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Custodian_user_id string `json:"custodian_user_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Remark            string `json:"remark,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
}

type DraftFunding struct {
	Nature       string `json:"nature,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Channel      string `json:"channel,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Amount       string `json:"amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Funding_year int64  `json:"funding_year,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1900,\"maximum\":2999}"`
	Cost_center  string `json:"cost_center,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Quota_number string `json:"quota_number,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
}

type DraftPaymentPlan struct {
	Sequence       int64            `json:"sequence" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":1000}"`
	Is_advance     bool             `json:"is_advance,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Description    string           `json:"description,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Planned_date   string           `json:"planned_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Advance_amount string           `json:"advance_amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Unit_amount    string           `json:"unit_amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Fiscal_amount  string           `json:"fiscal_amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Amount         string           `json:"amount,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})\\\\.[0-9]{2}$\"}"`
	Ratio          string           `json:"ratio,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0\\\\.[0-9]{6}|1\\\\.000000)$\"}"`
	Ratio_base     string           `json:"ratio_base,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":200,\"description\":\"本期比例的计算基数声明；未声明时不得默认等于合同金额。\"}"`
	Condition      PaymentCondition `json:"condition,omitempty" openapi:"{\"$ref\":\"#/components/schemas/PaymentCondition\"}"`
}

type DraftDeliveryPlan struct {
	Sequence     int64  `json:"sequence" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":1000}"`
	Item_id      string `json:"item_id,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Planned_date string `json:"planned_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Description  string `json:"description,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Quantity     string `json:"quantity,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})\\\\.[0-9]{6}$\"}"`
}

type DraftAcceptancePlan struct {
	Sequence     int64    `json:"sequence" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":1000}"`
	Planned_date string   `json:"planned_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Description  string   `json:"description,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Criteria     string   `json:"criteria,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Item_ids     []string `json:"item_ids,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":1000}" openapi_items:"{\"type\":\"string\",\"format\":\"uuid\"}"`
}

type PaymentCondition struct {
	Type                  string   `json:"type" openapi:"{\"type\":\"string\",\"enum\":[\"signed_contract\",\"all_goods_accepted\",\"partial_acceptance\",\"service_period_verified\",\"custom_policy\"]}"`
	Evidence_requirements []string `json:"evidence_requirements,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":30}" openapi_items:"{\"type\":\"string\",\"maxLength\":100}"`
	Due_rule              DueRule  `json:"due_rule,omitempty" openapi:"{\"$ref\":\"#/components/schemas/DueRule\"}"`
	Policy_ref            string   `json:"policy_ref,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
}

type DueRule struct {
	Trigger    string `json:"trigger" openapi:"{\"type\":\"string\",\"enum\":[\"fixed_date\",\"contract_signed\",\"acceptance_passed\",\"invoice_verified\",\"other_policy_event\"]}"`
	Days_after int64  `json:"days_after,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":0,\"maximum\":36500}"`
	Calendar   string `json:"calendar,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"calendar_days\",\"business_days\"]}"`
	Policy_ref string `json:"policy_ref,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
}

type PartyRef struct {
	Party_id           string                 `json:"party_id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Role               string                 `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"buyer\",\"supplier\",\"guarantor\",\"consortium_member\",\"other\"]}"`
	Name_snapshot      string                 `json:"name_snapshot" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Binding_id         string                 `json:"binding_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100,\"description\":\"来源案件中的主体绑定 ID；不填时服务端要求唯一有效绑定。\"}"`
	Reference_snapshot PartyReferenceSnapshot `json:"reference_snapshot,omitempty" openapi:"{\"$ref\":\"#/components/schemas/PartyReferenceSnapshot\",\"readOnly\":true}"`
}

type UnitRef struct {
	Id   string `json:"id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Name string `json:"name" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
}

type ProcurementRef struct {
	System          string                    `json:"system" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Result_id       string                    `json:"result_id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Package_id      string                    `json:"package_id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Snapshot_ref    string                    `json:"snapshot_ref" openapi:"{\"type\":\"string\",\"maxLength\":100,\"description\":\"同一合同快照中采购或中标材料的 material_version_id。\"}"`
	Source_snapshot ProcurementSourceSnapshot `json:"source_snapshot,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ProcurementSourceSnapshot\",\"readOnly\":true}"`
}

type Attribute struct {
	Name  string `json:"name" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Value string `json:"value" openapi:"{\"type\":\"string\",\"maxLength\":500}"`
	Unit  string `json:"unit,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":40}"`
}

type MaterialRef struct {
	Material_id         string `json:"material_id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Material_version_id string `json:"material_version_id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Sha256              string `json:"sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Purpose             string `json:"purpose" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"signed_contract\",\"supporting\",\"acceptance\",\"payment\",\"other\"]}"`
}

type ContractSourceCapability struct {
	Contract_id       string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Source_id         string `json:"source_id" openapi:"{\"type\":\"string\"}"`
	Source_kind       string `json:"source_kind" openapi:"{\"type\":\"string\",\"enum\":[\"mock\",\"real\",\"unconfigured\"]}"`
	Authority_mode    string `json:"authority_mode" openapi:"{\"type\":\"string\",\"const\":\"external\"}"`
	Read_only         bool   `json:"read_only" openapi:"{\"type\":\"boolean\",\"const\":true}"`
	Can_read_contract bool   `json:"can_read_contract" openapi:"{\"type\":\"boolean\"}"`
	Version_ordering  string `json:"version_ordering" openapi:"{\"type\":\"string\",\"enum\":[\"opaque\",\"monotonic-sequence\",\"unknown\"]}"`
	Connection_status string `json:"connection_status" openapi:"{\"type\":\"string\",\"const\":\"not_probed\"}"`
}

type ContractSourceObservationRequest struct {
	Event_id             string       `json:"event_id" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":300}"`
	External_contract_id string       `json:"external_contract_id" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":200}"`
	Source_version       string       `json:"source_version" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":200}"`
	Source_sequence      any          `json:"source_sequence,omitempty" openapi:"{\"type\":[\"integer\",\"null\"],\"minimum\":1,\"maximum\":9223372036854775807}"`
	Source_state         string       `json:"source_state" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Occurred_at          string       `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Case_org_id          string       `json:"case_org_id" openapi:"{\"type\":\"string\"}"`
	Case_id              string       `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Snapshot             DraftContent `json:"snapshot" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
}

type ContractSourceObservationResult struct {
	Observation_id         string `json:"observation_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id            string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Source_event_id        string `json:"source_event_id" openapi:"{\"type\":\"string\"}"`
	Source_kind            string `json:"source_kind" openapi:"{\"type\":\"string\",\"enum\":[\"mock\",\"real\"]}"`
	Authority_mode         string `json:"authority_mode" openapi:"{\"type\":\"string\",\"const\":\"external\"}"`
	Disposition            string `json:"disposition" openapi:"{\"type\":\"string\",\"enum\":[\"applied\",\"observation_only\",\"unknown\"]}"`
	Replayed               bool   `json:"replayed" openapi:"{\"type\":\"boolean\"}"`
	Source_version         string `json:"source_version" openapi:"{\"type\":\"string\"}"`
	Current_source_version any    `json:"current_source_version" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Contract_revision_id   string `json:"contract_revision_id,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Recorded_at            string `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type SourceRef struct {
	System         string `json:"system" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Id             string `json:"id" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Source_version string `json:"source_version" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
}

type ContractSummary struct {
	Contract_id    string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Authority_mode string `json:"authority_mode" openapi:"{\"type\":\"string\",\"enum\":[\"native\",\"external\"]}"`
	Name           string `json:"name" openapi:"{\"type\":\"string\"}"`
	Number         any    `json:"number,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Amount         any    `json:"amount,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Currency       any    `json:"currency,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Contract_state string `json:"contract_state" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"ready_to_sign\",\"registered\",\"performing\",\"closed\",\"terminated\",\"external_observed\"]}"`
	Workflow_state string `json:"workflow_state" openapi:"{\"type\":\"string\",\"enum\":[\"not_started\",\"in_review\",\"returned\",\"withdrawn\",\"approved\",\"terminated\",\"external_observed\"]}"`
	Payment_state  any    `json:"payment_state,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Row_version    int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Created_at     string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type SigningJSONValue any

type ContractSigningParty struct {
	Role string `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"buyer\",\"supplier\",\"witness\",\"other\"]}"`
	Name string `json:"name" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":200}"`
}

type ContractDeliveryRequest struct {
	Expected_row_version   int64         `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Contract_revision_id   string        `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Delivery_plan_sequence int64         `json:"delivery_plan_sequence,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Item_id                string        `json:"item_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Batch_reference        string        `json:"batch_reference" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":200}"`
	Quantity               string        `json:"quantity" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\"}"`
	Actual_at              string        `json:"actual_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Location               string        `json:"location" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":1000}"`
	Description            string        `json:"description,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":4000}"`
	Evidence               []MaterialRef `json:"evidence" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":50}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
}

type ContractDelivery struct {
	Delivery_id            string                    `json:"delivery_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id            string                    `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id   string                    `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Delivery_plan_sequence int64                     `json:"delivery_plan_sequence,omitempty" openapi:"{\"type\":\"integer\"}"`
	Item_id                string                    `json:"item_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_name              string                    `json:"item_name" openapi:"{\"type\":\"string\"}"`
	Batch_reference        string                    `json:"batch_reference" openapi:"{\"type\":\"string\"}"`
	Quantity               string                    `json:"quantity" openapi:"{\"type\":\"string\"}"`
	Unit                   string                    `json:"unit" openapi:"{\"type\":\"string\"}"`
	Actual_at              string                    `json:"actual_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Location               string                    `json:"location" openapi:"{\"type\":\"string\"}"`
	Description            string                    `json:"description" openapi:"{\"type\":\"string\"}"`
	Evidence               []ContractVersionMaterial `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
	Evidence_redacted      bool                      `json:"evidence_redacted,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Recorded_by            string                    `json:"recorded_by" openapi:"{\"type\":\"string\"}"`
	Recorded_at            string                    `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractFulfillmentItemSummary struct {
	Contract_revision_id          string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_id                       string `json:"item_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_name                     string `json:"item_name" openapi:"{\"type\":\"string\"}"`
	Unit                          string `json:"unit,omitempty" openapi:"{\"type\":\"string\"}"`
	Planned_quantity              string `json:"planned_quantity,omitempty" openapi:"{\"type\":\"string\"}"`
	Delivered_quantity            string `json:"delivered_quantity" openapi:"{\"type\":\"string\"}"`
	Qualified_quantity            string `json:"qualified_quantity" openapi:"{\"type\":\"string\"}"`
	Unallocated_quantity          string `json:"unallocated_quantity" openapi:"{\"type\":\"string\"}"`
	Pending_reinspection_quantity string `json:"pending_reinspection_quantity" openapi:"{\"type\":\"string\"}"`
}

type ContractLifecycleOverview struct{}

type ContractDeliveryList struct {
	Items       []ContractDelivery               `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractDelivery\"}"`
	Summary     []ContractFulfillmentItemSummary `json:"summary" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractFulfillmentItemSummary\"}"`
	Row_version int64                            `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ContractAcceptanceDefectInput struct {
	Prior_defect_id string `json:"prior_defect_id,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Description     string `json:"description" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":4000}"`
	Responsible     string `json:"responsible" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":300}"`
	Remediation_due string `json:"remediation_due" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Failed_quantity string `json:"failed_quantity" openapi:"{\"type\":\"string\"}"`
}

type ContractAcceptanceDefect struct {
	Defect_id       string `json:"defect_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Prior_defect_id string `json:"prior_defect_id,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Description     string `json:"description" openapi:"{\"type\":\"string\"}"`
	Responsible     string `json:"responsible" openapi:"{\"type\":\"string\"}"`
	Remediation_due string `json:"remediation_due" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Failed_quantity string `json:"failed_quantity" openapi:"{\"type\":\"string\"}"`
	Recorded_by     string `json:"recorded_by" openapi:"{\"type\":\"string\"}"`
	Recorded_at     string `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractAcceptanceRequest struct {
	Expected_row_version     int64                           `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Contract_revision_id     string                          `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Delivery_id              string                          `json:"delivery_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Acceptance_plan_sequence int64                           `json:"acceptance_plan_sequence,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Scope_start              string                          `json:"scope_start" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\"}"`
	Scope_end                string                          `json:"scope_end" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\"}"`
	Accepted_quantity        string                          `json:"accepted_quantity" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\",\"description\":\"已通过数量，按本次半开区间的起点开始占用前缀；其余后缀为失败数量。复验范围必须等于父事实的失败后缀。\"}"`
	Reinspection_of          string                          `json:"reinspection_of,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Rectification_ids        []string                        `json:"rectification_ids,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Actual_at                string                          `json:"actual_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Standard                 string                          `json:"standard" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":4000}"`
	Inspector_note           string                          `json:"inspector_note,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":4000}"`
	Defects                  []ContractAcceptanceDefectInput `json:"defects,omitempty" openapi:"{\"type\":\"array\",\"maxItems\":100}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractAcceptanceDefectInput\"}"`
	Evidence                 []MaterialRef                   `json:"evidence" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":50}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
}

type ContractRectificationRequest struct {
	Expected_row_version int64         `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Contract_revision_id string        `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Defect_id            string        `json:"defect_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Description          string        `json:"description" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":4000}"`
	Evidence             []MaterialRef `json:"evidence" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":50}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
}

type ContractRectification struct {
	Rectification_id     string                    `json:"rectification_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id          string                    `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id string                    `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Acceptance_id        string                    `json:"acceptance_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Defect_id            string                    `json:"defect_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Description          string                    `json:"description" openapi:"{\"type\":\"string\"}"`
	Evidence             []ContractVersionMaterial `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
	Evidence_redacted    bool                      `json:"evidence_redacted,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Recorded_by          string                    `json:"recorded_by" openapi:"{\"type\":\"string\"}"`
	Recorded_at          string                    `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractAcceptance struct {
	Acceptance_id            string                     `json:"acceptance_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id              string                     `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id     string                     `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Delivery_id              string                     `json:"delivery_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_id                  string                     `json:"item_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_name                string                     `json:"item_name" openapi:"{\"type\":\"string\"}"`
	Acceptance_plan_sequence int64                      `json:"acceptance_plan_sequence,omitempty" openapi:"{\"type\":\"integer\"}"`
	Scope_start              string                     `json:"scope_start" openapi:"{\"type\":\"string\"}"`
	Scope_end                string                     `json:"scope_end" openapi:"{\"type\":\"string\"}"`
	Quantity                 string                     `json:"quantity" openapi:"{\"type\":\"string\"}"`
	Accepted_quantity        string                     `json:"accepted_quantity" openapi:"{\"type\":\"string\"}"`
	Failed_quantity          string                     `json:"failed_quantity" openapi:"{\"type\":\"string\"}"`
	Unit                     string                     `json:"unit" openapi:"{\"type\":\"string\"}"`
	Result                   string                     `json:"result" openapi:"{\"type\":\"string\",\"enum\":[\"passed\",\"partial\",\"failed\"]}"`
	Reinspection_of          string                     `json:"reinspection_of,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Rectification_ids        []string                   `json:"rectification_ids,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Actual_at                string                     `json:"actual_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Standard                 string                     `json:"standard" openapi:"{\"type\":\"string\"}"`
	Inspector_note           string                     `json:"inspector_note" openapi:"{\"type\":\"string\"}"`
	Evidence                 []ContractVersionMaterial  `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
	Evidence_redacted        bool                       `json:"evidence_redacted,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Defects                  []ContractAcceptanceDefect `json:"defects" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractAcceptanceDefect\"}"`
	Rectifications           []ContractRectification    `json:"rectifications" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractRectification\"}"`
	Recorded_by              string                     `json:"recorded_by" openapi:"{\"type\":\"string\"}"`
	Recorded_at              string                     `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractAcceptanceList struct {
	Items       []ContractAcceptance             `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractAcceptance\"}"`
	Summary     []ContractFulfillmentItemSummary `json:"summary" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractFulfillmentItemSummary\"}"`
	Row_version int64                            `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ContractSigningCheckRequest struct {
	Baseline_revision_id  string                  `json:"baseline_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Signed_evidence       MaterialRef             `json:"signed_evidence" openapi:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
	Signed_content        DraftContent            `json:"signed_content" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
	Manual_comparison     ManualSigningComparison `json:"manual_comparison" openapi:"{\"$ref\":\"#/components/schemas/ManualSigningComparison\"}"`
	Legacy_approval_basis string                  `json:"legacy_approval_basis,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
}

type ContractSigningFieldChange struct {
	Path   string           `json:"path" openapi:"{\"type\":\"string\"}"`
	Change string           `json:"change" openapi:"{\"type\":\"string\",\"enum\":[\"added\",\"removed\",\"changed\"]}"`
	Before SigningJSONValue `json:"before,omitempty" openapi:"{\"$ref\":\"#/components/schemas/SigningJSONValue\"}"`
	After  SigningJSONValue `json:"after,omitempty" openapi:"{\"$ref\":\"#/components/schemas/SigningJSONValue\"}"`
}

type ContractSigningRestrictedChange struct {
	Path    string `json:"path" openapi:"{\"type\":\"string\"}"`
	Changed any    `json:"changed" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Reason  string `json:"reason,omitempty" openapi:"{\"type\":\"string\"}"`
}

type ContractSigningCheckResult struct {
	Contract_id          string                            `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Baseline_revision_id string                            `json:"baseline_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Comparison_method    string                            `json:"comparison_method" openapi:"{\"type\":\"string\",\"const\":\"structured_signed_terms/v1\"}"`
	Comparison_result    string                            `json:"comparison_result" openapi:"{\"type\":\"string\",\"enum\":[\"transcription_matches_revision\",\"material_difference\",\"comparison_unavailable\"]}"`
	Can_register         bool                              `json:"can_register" openapi:"{\"type\":\"boolean\"}"`
	Verification_status  string                            `json:"verification_status" openapi:"{\"type\":\"string\",\"enum\":[\"human_transcription_confirmed\",\"not_verified_against_source\"]}"`
	Approval_status      string                            `json:"approval_status" openapi:"{\"type\":\"string\",\"enum\":[\"approved\",\"negative_history\",\"no_history\",\"legacy_history_unknown_with_basis\"]}"`
	Fields               []ContractSigningFieldChange      `json:"fields" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSigningFieldChange\"}"`
	Restricted_fields    []ContractSigningRestrictedChange `json:"restricted_fields" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSigningRestrictedChange\"}"`
	Warnings             []string                          `json:"warnings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type ContractSigningRegistrationRequest struct {
	Expected_row_version      int64                   `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Baseline_revision_id      string                  `json:"baseline_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Signing_date              string                  `json:"signing_date" openapi:"{\"type\":\"string\",\"format\":\"date\",\"minimum\":\"1900-01-01\"}"`
	Signed_evidence           MaterialRef             `json:"signed_evidence" openapi:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
	Signed_content            DraftContent            `json:"signed_content" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
	Manual_comparison         ManualSigningComparison `json:"manual_comparison" openapi:"{\"$ref\":\"#/components/schemas/ManualSigningComparison\"}"`
	Legacy_approval_basis     string                  `json:"legacy_approval_basis,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Parties                   []ContractSigningParty  `json:"parties" openapi:"{\"type\":\"array\",\"minItems\":1,\"maxItems\":20}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSigningParty\"}"`
	Signature_evidence_status string                  `json:"signature_evidence_status,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"document_only\",\"external_evidence\"],\"default\":\"document_only\"}"`
	Signature_evidence_ref    string                  `json:"signature_evidence_ref,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":500}"`
}

type ContractSigningRegistration struct {
	Registration_id           string                  `json:"registration_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id               string                  `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id      string                  `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Signing_date              string                  `json:"signing_date" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
	Signed_material           ContractVersionMaterial `json:"signed_material" openapi:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
	Parties                   []ContractSigningParty  `json:"parties" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSigningParty\"}"`
	Signature_evidence_status string                  `json:"signature_evidence_status" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"document_only\",\"external_evidence\"]}"`
	Signature_evidence_ref    string                  `json:"signature_evidence_ref,omitempty" openapi:"{\"type\":\"string\"}"`
	Approval_basis            string                  `json:"approval_basis" openapi:"{\"type\":\"string\",\"enum\":[\"legacy_manual_basis\",\"approved_round\"]}"`
	Approval_basis_note       string                  `json:"approval_basis_note,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Approval_evidence_status  string                  `json:"approval_evidence_status" openapi:"{\"type\":\"string\",\"enum\":[\"legacy_unknown_with_manual_basis\",\"approved_round\"]}"`
	Approval_round_id         any                     `json:"approval_round_id" openapi:"{\"type\":[\"string\",\"null\"],\"format\":\"uuid\"}"`
	Comparison_method         string                  `json:"comparison_method" openapi:"{\"type\":\"string\",\"const\":\"structured_signed_terms/v1\"}"`
	Comparison_result         string                  `json:"comparison_result" openapi:"{\"type\":\"string\",\"const\":\"human_transcription_confirmed\"}"`
	Verification_status       string                  `json:"verification_status" openapi:"{\"type\":\"string\",\"const\":\"human_transcription_confirmed\"}"`
	Comparison_confirmed_by   string                  `json:"comparison_confirmed_by" openapi:"{\"type\":\"string\"}"`
	Comparison_confirmed_at   string                  `json:"comparison_confirmed_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Comparison_scope          string                  `json:"comparison_scope" openapi:"{\"type\":\"string\",\"const\":\"all_structured_business_fields_and_restricted_fields\"}"`
	Warnings                  []string                `json:"warnings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Registered_by             string                  `json:"registered_by" openapi:"{\"type\":\"string\"}"`
	Registered_at             string                  `json:"registered_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Contract_state            string                  `json:"contract_state,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"registered\"]}"`
	Row_version               int64                   `json:"row_version,omitempty" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ContractSigningRegistrationList struct {
	Items []ContractSigningRegistration `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSigningRegistration\"}"`
}

type ContractSupplementRequest struct {
	Expected_row_version int64        `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Parent_revision_id   string       `json:"parent_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Relation_type        string       `json:"relation_type" openapi:"{\"type\":\"string\",\"enum\":[\"supplementary_agreement\",\"change_order\"]}"`
	Reason               string       `json:"reason" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":2000}"`
	Draft                DraftContent `json:"draft" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
}

type ContractSupplement struct {
	Parent_contract_id     string `json:"parent_contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Supplement_contract_id string `json:"supplement_contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Parent_revision_id     string `json:"parent_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Relation_type          string `json:"relation_type" openapi:"{\"type\":\"string\",\"enum\":[\"supplementary_agreement\",\"change_order\"]}"`
	Reason                 string `json:"reason" openapi:"{\"type\":\"string\"}"`
	Linked_by              string `json:"linked_by" openapi:"{\"type\":\"string\"}"`
	Linked_at              string `json:"linked_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Contract_state         string `json:"contract_state" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"registered\",\"performing\",\"closed\",\"terminated\"]}"`
	Signing_date           string `json:"signing_date,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date\"}"`
}

type ContractSupplementResult struct {
	Supplement ContractSupplement `json:"supplement" openapi:"{\"$ref\":\"#/components/schemas/ContractSupplement\"}"`
	Contract   ContractDetail     `json:"contract" openapi:"{\"$ref\":\"#/components/schemas/ContractDetail\"}"`
}

type ContractSupplementList struct {
	Parent any                  `json:"parent,omitempty" openapi:"{\"oneOf\":[{\"$ref\":\"#/components/schemas/ContractSupplement\"},{\"type\":\"null\"}]}"`
	Items  []ContractSupplement `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSupplement\"}"`
}

type ContractDetail struct {
	Summary                        ContractSummary             `json:"summary" openapi:"{\"$ref\":\"#/components/schemas/ContractSummary\"}"`
	Current_revision_id            any                         `json:"current_revision_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Draft                          DraftContent                `json:"draft,omitempty" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
	Active_round_id                any                         `json:"active_round_id,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Allowed_commands               []string                    `json:"allowed_commands" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Source_ref                     SourceRef                   `json:"source_ref,omitempty" openapi:"{\"$ref\":\"#/components/schemas/SourceRef\"}"`
	Source_observed_at             string                      `json:"source_observed_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Signing_registration           ContractSigningRegistration `json:"signing_registration,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ContractSigningRegistration\"}"`
	Warnings                       []string                    `json:"warnings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Source_observed_state          string                      `json:"source_observed_state,omitempty" openapi:"{\"type\":\"string\"}"`
	Source_observation_disposition string                      `json:"source_observation_disposition,omitempty" openapi:"{\"type\":\"string\",\"enum\":[\"applied\",\"observation_only\",\"unknown\"]}"`
	Source_id                      string                      `json:"source_id,omitempty" openapi:"{\"type\":\"string\"}"`
}

type ContractVersionFreezeRequest struct {
	Expected_row_version int64  `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Case_id              string `json:"case_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":100,\"description\":\"原生草稿无来源案件链接时必填；已链接合同传入时必须与唯一来源案件一致。\"}"`
}

type ContractVersion struct {
	Contract_revision_id string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Revision_number      int64  `json:"revision_number" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Amount               any    `json:"amount" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Currency             any    `json:"currency" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Snapshot_digest      string `json:"snapshot_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Materials_digest     string `json:"materials_digest,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Content_fingerprint  string `json:"content_fingerprint,omitempty" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Amounts_reconciled   bool   `json:"amounts_reconciled" openapi:"{\"type\":\"boolean\"}"`
	Material_count       int64  `json:"material_count" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Frozen_by            string `json:"frozen_by" openapi:"{\"type\":\"string\"}"`
	Frozen_at            string `json:"frozen_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Audit_state          string `json:"audit_state" openapi:"{\"type\":\"string\",\"enum\":[\"unbound\",\"current\",\"stale\"]}"`
	Audit_gate_state     string `json:"audit_gate_state" openapi:"{\"type\":\"string\",\"enum\":[\"not_applicable\",\"blocked\",\"needs_human\"]}"`
}

type ContractVersionFreezeResult struct {
	Version             ContractVersion `json:"version" openapi:"{\"$ref\":\"#/components/schemas/ContractVersion\"}"`
	Contract_state      string          `json:"contract_state" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"ready_to_sign\",\"registered\",\"performing\",\"closed\",\"terminated\"]}"`
	Current_revision_id string          `json:"current_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Row_version         int64           `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Allowed_commands    []string        `json:"allowed_commands" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Source_case_id      string          `json:"source_case_id" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
}

type ContractVersionList struct {
	Items []ContractVersion `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersion\"}"`
}

type ContractPaymentEligibilityRequest struct {
	Contract_revision_id string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Payment_sequence     int64  `json:"payment_sequence" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Expected_row_version int64  `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ContractPaymentEligibility struct {
	Check_id             string   `json:"check_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id          string   `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id string   `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Payment_sequence     int64    `json:"payment_sequence" openapi:"{\"type\":\"integer\"}"`
	Status               string   `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"eligible\",\"blocked\",\"unknown\"]}"`
	Reasons              []string `json:"reasons" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Evidence             []string `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
	Checked_at           string   `json:"checked_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Contract_row_version int64    `json:"contract_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Initiates_payment    bool     `json:"initiates_payment" openapi:"{\"type\":\"boolean\",\"const\":false}"`
}

type ContractPaymentReceiptRequest struct {
	Contract_id          string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Payment_sequence     int64  `json:"payment_sequence" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Event_id             string `json:"event_id" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":300}"`
	Event_type           string `json:"event_type" openapi:"{\"type\":\"string\",\"enum\":[\"payment\",\"reversal\"]}"`
	Original_event_id    string `json:"original_event_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":300}"`
	Amount               string `json:"amount" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,15})(\\\\.[0-9]{1,2})?$\"}"`
	Currency             string `json:"currency" openapi:"{\"type\":\"string\",\"pattern\":\"^[A-Z]{3}$\"}"`
	Occurred_at          string `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractPaymentReceipt struct {
	Receipt_id               string `json:"receipt_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id              string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id     string `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Payment_sequence         int64  `json:"payment_sequence" openapi:"{\"type\":\"integer\"}"`
	Source_id                string `json:"source_id" openapi:"{\"type\":\"string\"}"`
	Source_key_id            string `json:"source_key_id" openapi:"{\"type\":\"string\"}"`
	Source_event_id          string `json:"source_event_id" openapi:"{\"type\":\"string\"}"`
	Event_type               string `json:"event_type" openapi:"{\"type\":\"string\",\"enum\":[\"payment\",\"reversal\"]}"`
	Original_source_event_id string `json:"original_source_event_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Amount                   string `json:"amount" openapi:"{\"type\":\"string\"}"`
	Currency                 string `json:"currency" openapi:"{\"type\":\"string\"}"`
	Occurred_at              string `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Recorded_at              string `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Payload_digest           string `json:"payload_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
}

type ContractPaymentSummary struct {
	Contract_id          string                   `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id string                   `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Payment_sequence     int64                    `json:"payment_sequence" openapi:"{\"type\":\"integer\"}"`
	Planned_amount       string                   `json:"planned_amount,omitempty" openapi:"{\"type\":\"string\"}"`
	Currency             string                   `json:"currency,omitempty" openapi:"{\"type\":\"string\"}"`
	Net_paid             string                   `json:"net_paid" openapi:"{\"type\":\"string\"}"`
	State                string                   `json:"state" openapi:"{\"type\":\"string\",\"enum\":[\"unpaid\",\"partial\",\"paid\",\"overpaid\",\"unknown\"]}"`
	Receipts             []ContractPaymentReceipt `json:"receipts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractPaymentReceipt\"}"`
}

type ContractAssetHandoverRequest struct {
	Expected_row_version int64         `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Contract_revision_id string        `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Asset_plan_id        string        `json:"asset_plan_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Delivery_id          string        `json:"delivery_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Acceptance_id        string        `json:"acceptance_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Scope_start          string        `json:"scope_start" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\"}"`
	Scope_end            string        `json:"scope_end" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\"}"`
	Handed_over_at       string        `json:"handed_over_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Location             string        `json:"location" openapi:"{\"type\":\"string\",\"maxLength\":1000}"`
	Transfer_note        string        `json:"transfer_note" openapi:"{\"type\":\"string\",\"maxLength\":2000}"`
	Evidence             []MaterialRef `json:"evidence,omitempty" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
}

type ContractAssetReceiptRequest struct {
	Contract_id       string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Handover_id       string `json:"handover_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Event_id          string `json:"event_id" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":300}"`
	Event_type        string `json:"event_type" openapi:"{\"type\":\"string\",\"enum\":[\"receipt\",\"reversal\"]}"`
	Original_event_id string `json:"original_event_id,omitempty" openapi:"{\"type\":\"string\",\"maxLength\":300}"`
	Asset_code        string `json:"asset_code" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Quantity          string `json:"quantity" openapi:"{\"type\":\"string\",\"pattern\":\"^(0|[1-9][0-9]{0,11})(\\\\.[0-9]{1,6})?$\"}"`
	Unit              string `json:"unit" openapi:"{\"type\":\"string\",\"maxLength\":100}"`
	Occurred_at       string `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractAssetReceipt struct {
	Receipt_id               string `json:"receipt_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id              string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Handover_id              string `json:"handover_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Source_id                string `json:"source_id" openapi:"{\"type\":\"string\"}"`
	Source_key_id            string `json:"source_key_id" openapi:"{\"type\":\"string\"}"`
	Source_event_id          string `json:"source_event_id" openapi:"{\"type\":\"string\"}"`
	Event_type               string `json:"event_type" openapi:"{\"type\":\"string\",\"enum\":[\"receipt\",\"reversal\"]}"`
	Original_source_event_id string `json:"original_source_event_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Asset_code               string `json:"asset_code" openapi:"{\"type\":\"string\"}"`
	Quantity                 string `json:"quantity" openapi:"{\"type\":\"string\"}"`
	Unit                     string `json:"unit" openapi:"{\"type\":\"string\"}"`
	Occurred_at              string `json:"occurred_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Recorded_at              string `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Payload_digest           string `json:"payload_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
}

type ContractAssetHandover struct {
	Handover_id                    string                    `json:"handover_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_id                    string                    `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Contract_revision_id           string                    `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Asset_plan_id                  string                    `json:"asset_plan_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Delivery_id                    string                    `json:"delivery_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_id                        string                    `json:"item_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Acceptance_id                  string                    `json:"acceptance_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Scope_start                    string                    `json:"scope_start" openapi:"{\"type\":\"string\"}"`
	Scope_end                      string                    `json:"scope_end" openapi:"{\"type\":\"string\"}"`
	Quantity                       string                    `json:"quantity" openapi:"{\"type\":\"string\"}"`
	Unit                           string                    `json:"unit" openapi:"{\"type\":\"string\"}"`
	Handed_over_at                 string                    `json:"handed_over_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Location                       string                    `json:"location" openapi:"{\"type\":\"string\"}"`
	Transfer_note                  string                    `json:"transfer_note" openapi:"{\"type\":\"string\"}"`
	Evidence                       []ContractVersionMaterial `json:"evidence" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
	Evidence_redacted              bool                      `json:"evidence_redacted,omitempty" openapi:"{\"type\":\"boolean\"}"`
	Department_code_claim          string                    `json:"department_code_claim,omitempty" openapi:"{\"type\":\"string\"}"`
	Department_name_claim          string                    `json:"department_name_claim,omitempty" openapi:"{\"type\":\"string\"}"`
	Department_verification        string                    `json:"department_verification" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"verified\"]}"`
	Custodian_user_id              string                    `json:"custodian_user_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Custodian_display_name         string                    `json:"custodian_display_name,omitempty" openapi:"{\"type\":\"string\"}"`
	Custodian_org_id               string                    `json:"custodian_org_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Custodian_directory_source     string                    `json:"custodian_directory_source,omitempty" openapi:"{\"type\":\"string\"}"`
	Custodian_directory_revision   string                    `json:"custodian_directory_revision,omitempty" openapi:"{\"type\":\"string\"}"`
	Custodian_directory_checked_at string                    `json:"custodian_directory_checked_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Custodian_verification         string                    `json:"custodian_verification" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"verified\"]}"`
	Assignment_verification        string                    `json:"assignment_verification" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"verified\"]}"`
	Booking_status                 string                    `json:"booking_status" openapi:"{\"type\":\"string\",\"enum\":[\"pending_booking\",\"partial_booking\",\"booked\",\"unknown\"]}"`
	Recorded_by                    string                    `json:"recorded_by" openapi:"{\"type\":\"string\"}"`
	Recorded_at                    string                    `json:"recorded_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Contract_row_version           int64                     `json:"contract_row_version" openapi:"{\"type\":\"integer\"}"`
	Receipts                       []ContractAssetReceipt    `json:"receipts" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractAssetReceipt\"}"`
}

type ContractAssetPlanSummary struct {
	Contract_revision_id    string                  `json:"contract_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Asset_plan_id           string                  `json:"asset_plan_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Item_id                 string                  `json:"item_id,omitempty" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Name                    string                  `json:"name,omitempty" openapi:"{\"type\":\"string\"}"`
	Planned_quantity        string                  `json:"planned_quantity,omitempty" openapi:"{\"type\":\"string\"}"`
	Unit                    string                  `json:"unit,omitempty" openapi:"{\"type\":\"string\"}"`
	Department_code         string                  `json:"department_code,omitempty" openapi:"{\"type\":\"string\"}"`
	Department_name         string                  `json:"department_name,omitempty" openapi:"{\"type\":\"string\"}"`
	Department_verification string                  `json:"department_verification" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"verified\"]}"`
	Custodian_user_id       string                  `json:"custodian_user_id,omitempty" openapi:"{\"type\":\"string\"}"`
	Fixed_asset_status      string                  `json:"fixed_asset_status" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"not_applicable\",\"true\"]}"`
	Plan_status             string                  `json:"plan_status" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"known\"]}"`
	Handovers               []ContractAssetHandover `json:"handovers" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractAssetHandover\"}"`
}

type ContractAssetList struct {
	Contract_id        string                     `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Row_version        int64                      `json:"row_version" openapi:"{\"type\":\"integer\"}"`
	Fixed_asset_status string                     `json:"fixed_asset_status" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"not_applicable\",\"true\"]}"`
	Items              []ContractAssetPlanSummary `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractAssetPlanSummary\"}"`
}

type ContractVersionMaterial struct {
	Material_id         string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version_id string `json:"material_version_id" openapi:"{\"type\":\"string\"}"`
	Material_version    int64  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Filename            string `json:"filename" openapi:"{\"type\":\"string\"}"`
	Digest              string `json:"digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Purpose             string `json:"purpose" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"signed_contract\",\"supporting\",\"acceptance\",\"payment\",\"other\"]}"`
	Case_id             string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Case_org_id         string `json:"case_org_id" openapi:"{\"type\":\"string\"}"`
}

type ContractVersionDetail struct {
	Version   ContractVersion           `json:"version" openapi:"{\"$ref\":\"#/components/schemas/ContractVersion\"}"`
	Draft     DraftContent              `json:"draft,omitempty" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
	Materials []ContractVersionMaterial `json:"materials" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionMaterial\"}"`
}

type ContractVersionFieldChange struct {
	Path           string `json:"path" openapi:"{\"type\":\"string\"}"`
	Category       string `json:"category" openapi:"{\"type\":\"string\",\"enum\":[\"amount\",\"payment\",\"subject_matter\",\"material\",\"party\",\"term\",\"other\"]}"`
	Classification string `json:"classification" openapi:"{\"type\":\"string\",\"enum\":[\"internal\",\"confidential\",\"restricted\"]}"`
	Change         string `json:"change" openapi:"{\"type\":\"string\",\"enum\":[\"added\",\"removed\",\"changed\"]}"`
	Before         any    `json:"before,omitempty"`
	After          any    `json:"after,omitempty"`
}

type ContractVersionRestrictedChange struct {
	Path    string `json:"path" openapi:"{\"type\":\"string\"}"`
	Changed any    `json:"changed" openapi:"{\"type\":[\"boolean\",\"null\"]}"`
	Reason  string `json:"reason,omitempty" openapi:"{\"type\":\"string\"}"`
}

type ContractVersionDiffSummary struct {
	Changed_fields     int64 `json:"changed_fields" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Added_fields       int64 `json:"added_fields" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Removed_fields     int64 `json:"removed_fields" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Restricted_changed int64 `json:"restricted_changed" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Restricted_unknown int64 `json:"restricted_unknown" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
}

type ContractVersionDiff struct {
	Contract_id          string                            `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	From_revision_id     any                               `json:"from_revision_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	To_revision_id       string                            `json:"to_revision_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	From_revision_number any                               `json:"from_revision_number" openapi:"{\"type\":[\"integer\",\"null\"]}"`
	To_revision_number   int64                             `json:"to_revision_number" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Changed              bool                              `json:"changed" openapi:"{\"type\":\"boolean\"}"`
	Fields               []ContractVersionFieldChange      `json:"fields" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionFieldChange\"}"`
	Restricted_fields    []ContractVersionRestrictedChange `json:"restricted_fields" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionRestrictedChange\"}"`
	Amount_terms         []ContractVersionFieldChange      `json:"amount_terms" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractVersionFieldChange\"}"`
	Summary              ContractVersionDiffSummary        `json:"summary" openapi:"{\"$ref\":\"#/components/schemas/ContractVersionDiffSummary\"}"`
}

type ContractDraftSummary struct {
	Contract_id    string `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Authority_mode string `json:"authority_mode" openapi:"{\"type\":\"string\",\"enum\":[\"native\",\"external\"]}"`
	Name           string `json:"name" openapi:"{\"type\":\"string\"}"`
	Number         any    `json:"number,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Amount         any    `json:"amount,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Currency       any    `json:"currency,omitempty" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Contract_state string `json:"contract_state" openapi:"{\"type\":\"string\"}"`
	Workflow_state string `json:"workflow_state" openapi:"{\"type\":\"string\"}"`
	Row_version    int64  `json:"row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Created_at     string `json:"created_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Updated_at     string `json:"updated_at,omitempty" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractDraftList struct {
	Items []ContractDraftSummary `json:"items" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractDraftSummary\"}"`
}

type ContractDraftCreateRequest struct {
	Expected_row_version int64        `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"const\":0,\"description\":\"新建必须为 0；非 0 返回 422。\"}"`
	Authority_mode       string       `json:"authority_mode" openapi:"{\"type\":\"string\",\"const\":\"native\"}"`
	Draft                DraftContent `json:"draft" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
}

type ContractDraftReplaceRequest struct {
	Expected_row_version int64        `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Replacement_draft    DraftContent `json:"replacement_draft" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
}

type ContractLegacyImportRequest struct {
	Expected_row_version          int64         `json:"expected_row_version" openapi:"{\"type\":\"integer\",\"const\":0}"`
	Authority_mode                string        `json:"authority_mode" openapi:"{\"type\":\"string\",\"const\":\"native\"}"`
	Source_ref                    SourceRef     `json:"source_ref" openapi:"{\"$ref\":\"#/components/schemas/SourceRef\"}"`
	Source_evidence               MaterialRef   `json:"source_evidence" openapi:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
	Snapshot                      DraftContent  `json:"snapshot" openapi:"{\"$ref\":\"#/components/schemas/DraftContent\"}"`
	Approval_history_status       string        `json:"approval_history_status" openapi:"{\"type\":\"string\",\"enum\":[\"unknown\",\"evidence_attached\"]}"`
	Historical_approval_materials []MaterialRef `json:"historical_approval_materials" openapi:"{\"type\":\"array\",\"maxItems\":100}" openapi_items:"{\"$ref\":\"#/components/schemas/MaterialRef\"}"`
	Reason                        string        `json:"reason" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":2000}"`
}

type PartyReferenceSnapshot struct {
	Binding_id           string `json:"binding_id" openapi:"{\"type\":\"string\"}"`
	Binding_version      int64  `json:"binding_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Case_role            string `json:"case_role" openapi:"{\"type\":\"string\",\"enum\":[\"customer\",\"supplier\",\"contractor\",\"service_provider\",\"other\"]}"`
	Binding_state        string `json:"binding_state" openapi:"{\"type\":\"string\",\"enum\":[\"active\",\"inactive\",\"pending_confirmation\"]}"`
	Subject_id           string `json:"subject_id" openapi:"{\"type\":\"string\"}"`
	Subject_version      int64  `json:"subject_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Subject_payload_hash string `json:"subject_payload_hash" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Verification_state   string `json:"verification_state" openapi:"{\"type\":\"string\"}"`
	Display_name         string `json:"display_name" openapi:"{\"type\":\"string\",\"maxLength\":200}"`
	Captured_at          string `json:"captured_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ProcurementSourceSnapshot struct {
	System              string `json:"system" openapi:"{\"type\":\"string\"}"`
	Result_id           string `json:"result_id" openapi:"{\"type\":\"string\"}"`
	Package_id          string `json:"package_id" openapi:"{\"type\":\"string\"}"`
	Snapshot_ref        string `json:"snapshot_ref" openapi:"{\"type\":\"string\"}"`
	Material_id         string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version_id string `json:"material_version_id" openapi:"{\"type\":\"string\"}"`
	Material_version    int64  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Material_role       string `json:"material_role" openapi:"{\"type\":\"string\",\"enum\":[\"procurement\",\"award\"]}"`
	Sha256              string `json:"sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Captured_at         string `json:"captured_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
}

type ContractSubjectReference struct {
	Party_id             string `json:"party_id" openapi:"{\"type\":\"string\"}"`
	Role                 string `json:"role" openapi:"{\"type\":\"string\",\"enum\":[\"buyer\",\"supplier\",\"guarantor\",\"consortium_member\",\"other\"]}"`
	Name_snapshot        string `json:"name_snapshot" openapi:"{\"type\":\"string\"}"`
	Binding_id           string `json:"binding_id" openapi:"{\"type\":\"string\"}"`
	Binding_version      int64  `json:"binding_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Case_role            string `json:"case_role" openapi:"{\"type\":\"string\",\"enum\":[\"customer\",\"supplier\",\"contractor\",\"service_provider\",\"other\"]}"`
	Binding_state        string `json:"binding_state" openapi:"{\"type\":\"string\",\"enum\":[\"active\",\"inactive\",\"pending_confirmation\"]}"`
	Subject_version      int64  `json:"subject_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Subject_payload_hash string `json:"subject_payload_hash" openapi:"{\"type\":\"string\"}"`
	Verification_state   string `json:"verification_state" openapi:"{\"type\":\"string\"}"`
	Frozen               bool   `json:"frozen" openapi:"{\"type\":\"boolean\"}"`
}

type ContractMaterialReference struct {
	Material_id         string `json:"material_id" openapi:"{\"type\":\"string\"}"`
	Material_version_id string `json:"material_version_id" openapi:"{\"type\":\"string\"}"`
	Sha256              string `json:"sha256" openapi:"{\"type\":\"string\",\"pattern\":\"^[a-f0-9]{64}$\"}"`
	Purpose             string `json:"purpose" openapi:"{\"type\":\"string\"}"`
	Material_version    int64  `json:"material_version" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	Material_role       string `json:"material_role" openapi:"{\"type\":\"string\",\"enum\":[\"procurement\",\"award\",\"draft_contract\",\"attachment\"]}"`
	Filename            string `json:"filename" openapi:"{\"type\":\"string\"}"`
	Media_type          string `json:"media_type" openapi:"{\"type\":\"string\"}"`
	Frozen              bool   `json:"frozen" openapi:"{\"type\":\"boolean\"}"`
	Original_path       string `json:"original_path" openapi:"{\"type\":\"string\"}"`
}

type ContractReferenceCheck struct {
	Contract_id          string                      `json:"contract_id" openapi:"{\"type\":\"string\",\"format\":\"uuid\"}"`
	Source               string                      `json:"source" openapi:"{\"type\":\"string\",\"enum\":[\"draft\",\"revision\"]}"`
	Contract_revision_id any                         `json:"contract_revision_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Source_case_id       string                      `json:"source_case_id" openapi:"{\"type\":\"string\"}"`
	Checked_at           string                      `json:"checked_at" openapi:"{\"type\":\"string\",\"format\":\"date-time\"}"`
	Subjects             []ContractSubjectReference  `json:"subjects" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractSubjectReference\"}"`
	Materials            []ContractMaterialReference `json:"materials" openapi:"{\"type\":\"array\"}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractMaterialReference\"}"`
	Procurement_result   ProcurementSourceSnapshot   `json:"procurement_result,omitempty" openapi:"{\"$ref\":\"#/components/schemas/ProcurementSourceSnapshot\"}"`
	Warnings             []string                    `json:"warnings" openapi:"{\"type\":\"array\"}" openapi_items:"{\"type\":\"string\"}"`
}

type ContractCitation struct {
	Case_id            string `json:"case_id" openapi:"{\"type\":\"string\"}"`
	Run_id             string `json:"run_id" openapi:"{\"type\":\"string\"}"`
	Attempt_id         string `json:"attempt_id" openapi:"{\"type\":\"string\"}"`
	Evidence_id        string `json:"evidence_id" openapi:"{\"type\":\"string\"}"`
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\"}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\"}"`
	Filename           string `json:"filename" openapi:"{\"type\":\"string\"}"`
	Original_digest    string `json:"original_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Parse_digest       string `json:"parse_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\"}"`
	Text               string `json:"text" openapi:"{\"type\":\"string\"}"`
	Material_id        any    `json:"material_id" openapi:"{\"type\":[\"string\",\"null\"]}"`
	Material_version   any    `json:"material_version" openapi:"{\"type\":[\"integer\",\"null\"],\"minimum\":0}"`
}

type ContractFactsSource struct {
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Original_digest    string `json:"original_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Normalized_digest  string `json:"normalized_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
}

type ContractFactsCitation struct {
	Document_id        string `json:"document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Parsed_document_id string `json:"parsed_document_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Original_digest    string `json:"original_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Normalized_digest  string `json:"normalized_digest" openapi:"{\"type\":\"string\",\"pattern\":\"^[0-9a-f]{64}$\"}"`
	Quote              string `json:"quote" openapi:"{\"type\":\"string\",\"minLength\":1,\"maxLength\":500}"`
	Start              int64  `json:"start" openapi:"{\"type\":\"integer\",\"minimum\":0}"`
	End                int64  `json:"end" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

type ContractFact struct {
	Field     string                  `json:"field" openapi:"{\"type\":\"string\",\"enum\":[\"parties\",\"contract_amount\",\"tax_treatment\",\"business_dates\",\"term\",\"payment_schedule\",\"subject_matter\",\"exceptions\"]}"`
	Status    string                  `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"known\",\"unknown\",\"conflicting\"]}"`
	Value     string                  `json:"value" openapi:"{\"type\":\"string\",\"maxLength\":1200}"`
	Citations []ContractFactsCitation `json:"citations" openapi:"{\"type\":\"array\",\"maxItems\":3}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractFactsCitation\"}"`
}

type ContractFactsProjection struct {
	Schema_version           string              `json:"schema_version" openapi:"{\"type\":\"string\",\"const\":\"contract-facts/v1\"}"`
	Attempt_id               string              `json:"attempt_id" openapi:"{\"type\":\"string\",\"minLength\":1}"`
	Status                   string              `json:"status" openapi:"{\"type\":\"string\",\"enum\":[\"suggested\",\"partial\"]}"`
	Structured_output_status string              `json:"structured_output_status" openapi:"{\"type\":\"string\",\"enum\":[\"valid\",\"invalid\",\"not_returned\"]}"`
	Source                   ContractFactsSource `json:"source" openapi:"{\"$ref\":\"#/components/schemas/ContractFactsSource\"}"`
	Input_codepoints         int64               `json:"input_codepoints" openapi:"{\"type\":\"integer\",\"minimum\":1,\"maximum\":32000}"`
	Input_truncated          bool                `json:"input_truncated" openapi:"{\"type\":\"boolean\"}"`
	Fields                   []ContractFact      `json:"fields" openapi:"{\"type\":\"array\",\"minItems\":8,\"maxItems\":8}" openapi_items:"{\"$ref\":\"#/components/schemas/ContractFact\"}"`
}
