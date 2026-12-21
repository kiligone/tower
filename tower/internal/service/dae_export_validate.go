package service

import (
	"context"
	"strings"

	"github.com/kenzok8/tower/internal/generator"
	"github.com/kenzok8/tower/internal/model"
)

// honkIncludeBlock is what a honk export references instead of its own global
// section.
const honkIncludeBlock = "include {\n    system.dae\n}"

// honkValidationGlobal stands in for honk's /etc/honk/system.dae while the
// routing table is validated.
const honkValidationGlobal = "global {\n    tproxy_port: 12345\n    lan_interface: br-lan\n    wan_interface: auto\n}"

// validateDAEExport proves a dae or honk export against the device DAT files.
//
// honk only warns about an unknown geosite/geoip code ("rule will never match"),
// so a typo would ship a rule that silently never matches. Both cores read the
// same /usr/share/v2ray DAT files, and dae validate fails loudly on an unknown
// code, so the honk config is validated with its include block rewritten.
//
// A device without the dae binary cannot prove anything, so validation is
// skipped rather than failing the export. Preflight reports the skip so the
// operator knows the config was not verified locally.
func (s *Service) validateDAEExport(ctx context.Context, target model.ClientTarget, content string) error {
	switch target {
	case model.ClientDAE, model.ClientHonk:
		if !daeValidatorAvailable() {
			return nil
		}
	default:
		return nil
	}
	switch target {
	case model.ClientDAE:
		return s.daeValidate(ctx, content)
	default:
		return s.daeValidate(ctx, honkValidationConfig(content))
	}
}

// daeValidateSkippedWarning explains an export that could not be verified here.
//
// Informational on purpose: the configuration itself is complete, so this must
// never push a preflight into degraded or block an export.
func daeValidateSkippedWarning() generator.PreflightWarning {
	return generator.PreflightWarning{
		ID:            "dae_validate_skipped",
		Code:          "dae_validate_skipped",
		Location:      "template",
		Message:       "未检测到 /usr/bin/dae，已跳过设备校验；配置完整但未在本机验证，导入前请在目标设备确认",
		Informational: true,
	}
}

// honkValidationConfig swaps honk's include block for a minimal global section and
// drops the subscription block: honk's `ua:`/`route:` entry options are not dae
// syntax, and dae does not fetch subscriptions while validating.
func honkValidationConfig(content string) string {
	if strings.Contains(content, honkIncludeBlock) {
		content = strings.Replace(content, honkIncludeBlock, honkValidationGlobal, 1)
	}
	return stripTopLevelBlock(content, "subscription {")
}

// stripTopLevelBlock removes one top-level block, from its header to the closing
// brace in the first column. Nested blocks are indented, so they cannot end it.
func stripTopLevelBlock(content, header string) string {
	if !strings.Contains(content, header) {
		return content
	}
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	skipping := false
	for _, line := range lines {
		switch {
		case skipping && line == "}":
			skipping = false
		case skipping:
		case line == header:
			skipping = true
		default:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
