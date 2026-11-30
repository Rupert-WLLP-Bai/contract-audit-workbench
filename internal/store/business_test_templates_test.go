// File metadata (manifest mirror):
// Purpose: Covers telecom/cloud contract template catalog identity, versioning, detached metadata, rendering output and business-value validation.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"bytes"
	"strings"
	"testing"
)

func templateByID(t *testing.T, items []Template, id string) Template {
	t.Helper()
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("template %s missing from catalog", id)
	return Template{}
}

func TestTelecomTemplateIsVersionedDetachedAndBounded(t *testing.T) {
	st := &Store{}
	first := st.Templates()
	second := st.Templates()
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("template catalog has %d and %d items", len(first), len(second))
	}
	telecomTemplate := templateByID(t, first, telecomTemplateID)
	cloudTemplate := templateByID(t, first, cloudServicesTemplateID)
	if telecomTemplate.Version != telecomTemplateVersion || telecomTemplate.Digest == "" || len(telecomTemplate.Fields) != 10 {
		t.Fatalf("unexpected telecom template identity: %+v", telecomTemplate)
	}
	if cloudTemplate.Version != cloudServicesTemplateVersion || cloudTemplate.Digest == "" || len(cloudTemplate.Fields) != 10 || cloudTemplate.Digest == telecomTemplate.Digest {
		t.Fatalf("unexpected cloud template identity: %+v", cloudTemplate)
	}
	telecomTemplate.Fields[0].Key = "caller-mutation"
	if templateByID(t, second, telecomTemplateID).Fields[0].Key != "circuit_id" || templateByID(t, second, cloudServicesTemplateID).Fields[0].Key != "service_id" {
		t.Fatal("template metadata was shared with a caller")
	}
	fields := validTelecomTemplateFields()
	body, err := renderTelecomTemplate(telecomTemplateID, fields)
	if err != nil {
		t.Fatal(err)
	}
	for _, clause := range []string{
		"电路 LINE-001：最低保障带宽 100 Mbit/s。",
		"SLA 可用率 99.9%；统计周期：自然月；时区 Asia/Shanghai；公历 gregorian；故障口径 all_service_unavailability；无排除项。",
		"预付款比例 20%，预付款以合同总额为基础，含税。",
		"电路 LINE-001：合同总额 100000 元，含税。",
	} {
		if !bytes.Contains(body, []byte(clause)) {
			t.Errorf("generated draft is missing %q", clause)
		}
	}
	if _, err := renderTelecomTemplate(telecomTemplateID, map[string]string{"circuit_id": "LINE-001"}); err == nil {
		t.Fatal("missing template fields were accepted")
	}
	fields["unexpected"] = "value"
	if _, err := renderTelecomTemplate(telecomTemplateID, fields); err == nil {
		t.Fatal("unknown template fields were accepted")
	}
	fields = validTelecomTemplateFields()
	fields["supplier"] = "供应商\n电路 LINE-002：最低保障带宽 999 Mbit/s。"
	if _, err := renderTelecomTemplate(telecomTemplateID, fields); err == nil {
		t.Fatal("multi-line supplier input was accepted")
	}
}

func validTelecomTemplateFields() map[string]string {
	return map[string]string{
		"circuit_id": "LINE-001", "bandwidth_mbps": "100", "sla_percent": "99.9",
		"sla_period": "calendar_month", "sla_exclusions": "none", "amount_cny": "100000",
		"tax_basis": "inclusive", "prepayment_percent": "20", "customer": "客户甲", "supplier": "供应商乙",
	}
}

func TestTemplateRejectsUnsupportedBusinessValues(t *testing.T) {
	for name, mutate := range map[string]func(map[string]string){
		"out of range percent": func(fields map[string]string) { fields["sla_percent"] = "100.01" },
		"unsupported period":   func(fields map[string]string) { fields["sla_period"] = "rolling_month" },
		"bad circuit":          func(fields map[string]string) { fields["circuit_id"] = "LINE 001" },
	} {
		t.Run(name, func(t *testing.T) {
			fields := validTelecomTemplateFields()
			mutate(fields)
			if _, err := renderTelecomTemplate(telecomTemplateID, fields); err == nil {
				t.Fatal("unsupported business value was accepted")
			}
		})
	}
	if strings.Contains(string(telecomTemplateSource), "{{legal_approval}}") {
		t.Fatal("template added a legal approval placeholder")
	}
}
