package postgres

import (
	"context"
	"fmt"
	"time"

	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
)

// The group edit checks durable configuration and fresh model observations.
// Temporary cooldown and limits remain runtime decisions.
func (r *CommercialRepo) validatePoolForGroup(ctx context.Context, tx dbgen.DBTX, groupID, poolID string) error {
	status, provider, err := lockOAuthPoolState(ctx, tx, poolID)
	if err != nil {
		return err
	}
	if status != "active" {
		return domain.NewValidationError("target_id", "账号池需要先启用")
	}

	credentials, err := tx.Query(ctx, `
 SELECT c.id::text,c.token_version FROM ai_provider_oauth_credentials c
 JOIN ai_credential_pools p ON p.id=c.pool_id
 WHERE c.pool_id=$1::uuid AND c.provider_type=$2 AND c.status='active' AND c.access_token_ciphertext<>''
 AND (p.oauth_strategy<>'weighted' OR c.weight>0)
 AND (c.expires_at IS NULL OR c.expires_at>now() OR COALESCE(c.refresh_token_ciphertext,'')<>'')
 FOR SHARE OF c`, poolID, string(provider))
	if err != nil {
		return err
	}
	confirmed := map[string]bool{}
	usable := 0
	now := time.Now().UnixMilli()
	for credentials.Next() {
		ref := domain.CredentialModelIdentity{PoolID: poolID, ProviderType: provider}
		if err := credentials.Scan(&ref.ID, &ref.TokenVersion); err != nil {
			credentials.Close()
			return err
		}
		usable++
		if r.poolModels == nil {
			continue
		}
		snapshot := r.poolModels.CachedCredentialModels(ref)
		if (snapshot.Source == "cache" || snapshot.Source == "live") && snapshot.ValidUntil > now {
			for _, model := range snapshot.Models {
				confirmed[model] = true
			}
		}
	}
	credentials.Close()
	if err := credentials.Err(); err != nil {
		return err
	}
	if usable == 0 {
		return domain.NewValidationError("target_id", "账号池缺少可用凭据，请添加或更新凭据")
	}

	bindings, err := tx.Query(ctx, `
 SELECT m.model_code,COALESCE(NULLIF(m.upstream_model_name,''),m.model_code),m.capability_type,
 EXISTS(SELECT 1 FROM ai_price_book_entries e JOIN ai_price_books b ON b.id=e.price_book_id AND b.status='active'
  WHERE e.price_book_id=p.price_book_id AND e.model_code=m.model_code AND e.capability_type=m.capability_type),
 EXISTS(SELECT 1 FROM ai_price_book_entries e JOIN ai_price_books b ON b.id=e.price_book_id AND b.status='active'
  WHERE e.price_book_id=g.retail_price_book_id AND e.model_code=m.model_code AND e.capability_type=m.capability_type)
 FROM ai_upstream_models m JOIN ai_credential_pools p ON p.id=m.upstream_id
 JOIN ai_groups g ON g.id=$1::uuid
 WHERE m.upstream_kind='oauth_pool' AND m.upstream_id=$2::uuid AND m.status='active'
 ORDER BY m.model_code,m.capability_type`, groupID, poolID)
	if err != nil {
		return err
	}
	defer bindings.Close()
	count := 0
	for bindings.Next() {
		var model, upstream, capability string
		var poolPrice, groupPrice bool
		if err := bindings.Scan(&model, &upstream, &capability, &poolPrice, &groupPrice); err != nil {
			return err
		}
		count++
		switch {
		case !domain.AnyProtocolSupportsCapability([]domain.UpstreamProtocol{domain.FixedProviderProtocol(provider)}, domain.CapabilityType(capability)):
			return domain.NewValidationError("target_id", fmt.Sprintf("模型 %s 与账号池协议不兼容", model))
		case !confirmed[upstream]:
			return domain.NewValidationError("target_id", fmt.Sprintf("模型 %s 尚无可用凭据确认支持，请刷新账号模型或停用该绑定", model))
		case !poolPrice:
			return domain.NewValidationError("target_id", fmt.Sprintf("模型 %s 缺少账号池价卡条目", model))
		case !groupPrice:
			return domain.NewValidationError("target_id", fmt.Sprintf("模型 %s 缺少分组零售价卡条目", model))
		}
	}
	if err := bindings.Err(); err != nil {
		return err
	}
	if count == 0 {
		return domain.NewValidationError("target_id", "账号池没有启用的模型绑定")
	}
	return nil
}
