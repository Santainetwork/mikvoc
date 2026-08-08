package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"

	"mikvoc/internal/database"
)

type BulkOperationResult struct {
	RouterID int    `json:"router_id"`
	Success  bool   `json:"success"`
	Error    string `json:"error,omitempty"`
	Action   string `json:"action"`
}

type BulkAssetUpdateResult struct {
	SuccessCount int                   `json:"success_count"`
	FailureCount int                   `json:"failure_count"`
	Results      []BulkOperationResult `json:"results"`
	RolledBack   bool                  `json:"rolled_back"`
}

type BulkAssetDeleteResult struct {
	SuccessCount int                   `json:"success_count"`
	FailureCount int                   `json:"failure_count"`
	Results      []BulkOperationResult `json:"results"`
	RolledBack   bool                  `json:"rolled_back"`
}

type BulkOperationsService struct{}

func NewBulkOperations() *BulkOperationsService { return &BulkOperationsService{} }

const (
	keyLogoURL        = "tpl_logo_url"
	keyBgImage        = "tpl_bg_image"
	keyAssetsZip      = "tpl_custom_assets_zip"
	keyAssetsManifest = "tpl_custom_assets_manifest"
	actionAssetUpdate = "asset_update"
	actionAssetDelete = "asset_delete"
)

func bulkNormalizeIDs(routerIDs []int) ([]int, []BulkOperationResult, string) {
	seen := map[int]bool{}
	unique := make([]int, 0, len(routerIDs))
	var bad []BulkOperationResult
	for _, id := range routerIDs {
		if id <= 0 {
			bad = append(bad, BulkOperationResult{
				RouterID: id,
				Success:  false,
				Error:    fmt.Sprintf("invalid router id %d", id),
			})
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(bad) > 0 {
		return nil, bad, "invalid router ids"
	}
	return unique, nil, ""
}

func bulkRouterKeys(assetType string) ([]string, error) {
	switch assetType {
	case "logo":
		return []string{keyLogoURL}, nil
	case "background":
		return []string{keyBgImage}, nil
	case "assets":
		return []string{keyAssetsZip, keyAssetsManifest}, nil
	}
	return nil, fmt.Errorf("invalid asset type %q (allowed: logo, background, assets)", assetType)
}

func bulkVerifyRouters(tx *sql.Tx, ids []int, action string) ([]BulkOperationResult, error) {
	var missing []BulkOperationResult
	for _, id := range ids {
		var one int
		err := tx.QueryRow(`SELECT 1 FROM routers WHERE id = ?`, id).Scan(&one)
		if err == sql.ErrNoRows {
			missing = append(missing, BulkOperationResult{
				RouterID: id,
				Success:  false,
				Error:    fmt.Sprintf("router %d not found", id),
				Action:   action,
			})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("verify router %d: %w", id, err)
		}
	}
	return missing, nil
}

func validateAssetURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if !u.IsAbs() || u.Host == "" {
		return fmt.Errorf("invalid URL %q: must be absolute with a host", raw)
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return fmt.Errorf("invalid URL %q: scheme must be http or https", raw)
	}
	return nil
}

func (s *BulkOperationsService) BulkAssetUpdate(routerIDs []int, logoURL, backgroundURL string) (*BulkAssetUpdateResult, error) {
	res := &BulkAssetUpdateResult{}
	updates := map[string]string{}
	for _, in := range []struct {
		key, raw string
	}{{keyLogoURL, logoURL}, {keyBgImage, backgroundURL}} {
		if v := strings.TrimSpace(in.raw); v != "" {
			if err := validateAssetURL(v); err != nil {
				res.RolledBack = true
				return res, fmt.Errorf("bulk asset update: %s: %w", in.key, err)
			}
			updates[in.key] = v
		}
	}
	if len(updates) == 0 {
		return res, nil
	}
	ids, bad, badErr := bulkNormalizeIDs(routerIDs)
	if len(bad) > 0 {
		res.Results = bad
		res.FailureCount = len(bad)
		res.RolledBack = true
		return res, errors.New(badErr)
	}
	if len(ids) == 0 {
		return res, nil
	}
	if database.DB == nil {
		return nil, errors.New("database not initialized")
	}
	tx, err := database.DB.Begin()
	if err != nil {
		return nil, fmt.Errorf("bulk asset update (begin): %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	missing, err := bulkVerifyRouters(tx, ids, actionAssetUpdate)
	if err != nil {
		res.RolledBack = true
		return res, err
	}
	if len(missing) > 0 {
		res.Results = missing
		res.FailureCount = len(missing)
		res.RolledBack = true
		return res, fmt.Errorf("bulk asset update aborted: %d router(s) not found", len(missing))
	}

	upsert := `INSERT INTO router_settings(router_id,key,value) VALUES(?,?,?) ON CONFLICT(router_id,key) DO UPDATE SET value=excluded.value`
	keys := []string{}
	if _, ok := updates[keyLogoURL]; ok {
		keys = append(keys, keyLogoURL)
	}
	if _, ok := updates[keyBgImage]; ok {
		keys = append(keys, keyBgImage)
	}
	for _, id := range ids {
		for _, key := range keys {
			if _, err := tx.Exec(upsert, id, key, updates[key]); err != nil {
				res.RolledBack = true
				res.FailureCount = len(ids)
				for _, rid := range ids {
					r := BulkOperationResult{RouterID: rid, Success: false, Action: actionAssetUpdate, Error: "rolled back"}
					if rid == id {
						r.Error = fmt.Sprintf("write %s: %v", key, err)
					}
					res.Results = append(res.Results, r)
				}
				log.Printf("bulk asset update: write router %d key %s failed, rolled back: %v", id, key, err)
				return res, fmt.Errorf("bulk asset update router %d: %w", id, err)
			}
		}
		res.Results = append(res.Results, BulkOperationResult{RouterID: id, Success: true, Action: actionAssetUpdate})
	}
	if err := tx.Commit(); err != nil {
		res.RolledBack = true
		res.FailureCount = len(ids)
		for i := range res.Results {
			res.Results[i].Success = false
			res.Results[i].Error = "commit failed: " + err.Error()
		}
		return res, fmt.Errorf("bulk asset update (commit): %w", err)
	}
	committed = true
	res.SuccessCount = len(ids)
	log.Printf("bulk asset update: applied %v to %d router(s)", keys, len(ids))
	return res, nil
}

func (s *BulkOperationsService) BulkAssetDelete(routerIDs []int, assetType string) (*BulkAssetDeleteResult, error) {
	res := &BulkAssetDeleteResult{}
	keys, err := bulkRouterKeys(assetType)
	if err != nil {
		res.RolledBack = true
		return res, err
	}
	ids, bad, badErr := bulkNormalizeIDs(routerIDs)
	if len(bad) > 0 {
		res.Results = bad
		res.FailureCount = len(bad)
		res.RolledBack = true
		return res, errors.New(badErr)
	}
	if len(ids) == 0 {
		return res, nil
	}
	if database.DB == nil {
		return nil, errors.New("database not initialized")
	}
	tx, err := database.DB.Begin()
	if err != nil {
		return nil, fmt.Errorf("bulk asset delete (begin): %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	missing, err := bulkVerifyRouters(tx, ids, actionAssetDelete)
	if err != nil {
		res.RolledBack = true
		return res, err
	}
	if len(missing) > 0 {
		res.Results = missing
		res.FailureCount = len(missing)
		res.RolledBack = true
		return res, fmt.Errorf("bulk asset delete aborted: %d router(s) not found", len(missing))
	}

	del := `DELETE FROM router_settings WHERE router_id = ? AND key = ?`
	for _, id := range ids {
		for _, key := range keys {
			if _, err := tx.Exec(del, id, key); err != nil {
				res.RolledBack = true
				res.FailureCount = len(ids)
				for _, rid := range ids {
					r := BulkOperationResult{RouterID: rid, Success: false, Action: actionAssetDelete, Error: "rolled back"}
					if rid == id {
						r.Error = fmt.Sprintf("delete %s: %v", key, err)
					}
					res.Results = append(res.Results, r)
				}
				log.Printf("bulk asset delete: router %d key %s failed, rolled back: %v", id, key, err)
				return res, fmt.Errorf("bulk asset delete router %d: %w", id, err)
			}
		}
		res.Results = append(res.Results, BulkOperationResult{RouterID: id, Success: true, Action: actionAssetDelete})
	}
	if err := tx.Commit(); err != nil {
		res.RolledBack = true
		res.FailureCount = len(ids)
		for i := range res.Results {
			res.Results[i].Success = false
			res.Results[i].Error = "commit failed: " + err.Error()
		}
		return res, fmt.Errorf("bulk asset delete (commit): %w", err)
	}
	committed = true
	res.SuccessCount = len(ids)
	log.Printf("bulk asset delete: removed %v from %d router(s)", keys, len(ids))
	return res, nil
}
