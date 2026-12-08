package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	deploymentPollInterval = 2 * time.Second
	deploymentPageSize     = 200
)

type boundResource struct {
	ResourceType string
	Region       string
	Count        int
}

type boundResourceRegion struct {
	Region       string
	TotalCount   int
	Error        string
	Environments []struct {
		AccessService struct{ TotalCount int }
		HostService   struct{ TotalCount int }
	}
}

type resourceTypeRegions struct {
	ResourceType string
	Regions      []string
}

type certificateUpdate struct {
	CertificateId        string
	OldCertificateId     string
	ResourceTypes        []string
	ResourceTypesRegions []resourceTypeRegions `json:",omitempty"`
}

func migrate(ctx context.Context, call apiCall, oldID, newID string, apply bool) error {
	bindings, err := discoverBindings(ctx, call, oldID)
	if err != nil || !apply || oldID == newID {
		return err
	}
	return migrateBindings(ctx, call, oldID, newID, bindings)
}

func migrateBindings(ctx context.Context, call apiCall, oldID, newID string, bindings []boundResource) error {
	if len(bindings) == 0 || oldID == newID {
		return nil
	}
	if oldID == "" || newID == "" {
		return errors.New("certificate migration requires both the old and new certificate IDs")
	}
	request := certificateUpdate{OldCertificateId: oldID, CertificateId: newID}
	regionsByType := make(map[string][]string)
	for _, binding := range bindings {
		if binding.ResourceType == "cdn" {
			// CDN uses a separate update that preserves the domain's HTTPS settings.
			continue
		}
		var regions []string
		switch binding.ResourceType {
		case "clb", "tke", "apigateway", "waf", "tcb", "tse", "cos", "mqtt", "scf", "tdmq":
			if binding.Region == "" {
				return fmt.Errorf("certificate %s has %s bindings without a region", oldID, binding.ResourceType)
			}
			regions = []string{binding.Region}
		case "live", "ddos", "teo", "vod", "gaap":
		default:
			return fmt.Errorf("certificate %s has bindings to unsupported migration resource type %q", oldID, binding.ResourceType)
		}
		regionsByType[binding.ResourceType] = append(regionsByType[binding.ResourceType], regions...)
	}
	request.ResourceTypes = slices.Sorted(maps.Keys(regionsByType))
	if len(request.ResourceTypes) == 0 {
		return nil
	}
	for _, resourceType := range request.ResourceTypes {
		regions := regionsByType[resourceType]
		if len(regions) > 0 {
			slices.Sort(regions)
			request.ResourceTypesRegions = append(request.ResourceTypesRegions, resourceTypeRegions{resourceType, slices.Compact(regions)})
		}
	}

	recordID, err := startCertificateUpdate(ctx, call, request)
	if err != nil {
		return fmt.Errorf("start certificate migration %s to %s: %w", oldID, newID, err)
	}
	if err := waitForCertificateUpdate(ctx, call, recordID, oldID, newID); err != nil {
		return fmt.Errorf("certificate migration %s to %s, record %d: %w", oldID, newID, recordID, err)
	}
	remaining, err := discoverBindings(ctx, call, oldID)
	if err != nil {
		return fmt.Errorf("verify certificate migration %s to %s, record %d: %w", oldID, newID, recordID, err)
	}
	var scopes []string
	for _, binding := range remaining {
		if binding.ResourceType == "cdn" {
			continue
		}
		scope := binding.ResourceType
		if binding.Region != "" {
			scope += "/" + binding.Region
		}
		scopes = append(scopes, fmt.Sprintf("%s (%d)", scope, binding.Count))
	}
	if len(scopes) > 0 {
		return fmt.Errorf("certificate migration %s to %s, record %d left old bindings: %s", oldID, newID, recordID, strings.Join(scopes, ", "))
	}
	return nil
}

func discoverBindings(ctx context.Context, call apiCall, certID string) ([]boundResource, error) {
	if certID == "" {
		return nil, errors.New("binding discovery requires a certificate ID")
	}
	var created struct {
		CertTaskIds []struct{ CertId, TaskId string }
	}
	params := struct {
		CertificateIds []string
		IsCache        int
	}{[]string{certID}, 0}
	if err := call(ctx, "CreateCertificateBindResourceSyncTask", params, &created); err != nil {
		return nil, fmt.Errorf("start binding discovery for certificate %s: %w", certID, err)
	}
	for _, task := range created.CertTaskIds {
		if task.CertId == certID && task.TaskId != "" {
			bindings, err := readBindingTask(ctx, call, task.TaskId)
			if err != nil {
				return nil, fmt.Errorf("discover bindings for certificate %s, task %s: %w", certID, task.TaskId, err)
			}
			return bindings, nil
		}
	}
	return nil, fmt.Errorf("binding discovery returned no task ID for certificate %s", certID)
}

type bindingTask struct {
	TaskId             string
	Status             *int
	Error              *struct{ Code, Message string }
	BindResourceResult []struct {
		ResourceType             string
		BindResourceRegionResult []boundResourceRegion
	}
}

func readBindingTask(ctx context.Context, call apiCall, taskID string) ([]boundResource, error) {
	params := struct{ TaskIds []string }{[]string{taskID}}
	for {
		var response struct{ SyncTaskBindResourceResult []bindingTask }
		if err := call(ctx, "DescribeCertificateBindResourceTaskResult", params, &response); err != nil {
			return nil, err
		}
		for _, task := range response.SyncTaskBindResourceResult {
			if task.TaskId != taskID {
				continue
			}
			if task.Status == nil {
				return nil, errors.New("binding task response is missing its status")
			}
			if task.Error != nil && (task.Error.Code != "" || task.Error.Message != "") {
				return nil, fmt.Errorf("binding task failed (%s): %s", task.Error.Code, task.Error.Message)
			}
			switch *task.Status {
			case 0:
			case 1:
				return readBindingScopes(ctx, call, task)
			default:
				return nil, fmt.Errorf("binding task failed with status %d", *task.Status)
			}
			break
		}
		if err := waitForDeploymentPoll(ctx); err != nil {
			return nil, err
		}
	}
}

func readBindingScopes(ctx context.Context, call apiCall, task bindingTask) ([]boundResource, error) {
	type scope struct{ resourceType, region string }
	counts := make(map[scope]int)
	add := func(resourceType string, regions []boundResourceRegion) error {
		for _, region := range regions {
			if region.Error != "" {
				return fmt.Errorf("query %s bindings in region %q: %s", resourceType, region.Region, region.Error)
			}
			if region.TotalCount < 0 {
				return fmt.Errorf("query %s bindings in region %q returned an invalid count", resourceType, region.Region)
			}
			count := region.TotalCount
			if resourceType == "tcb" && len(region.Environments) > 0 {
				nestedCount := 0
				for _, env := range region.Environments {
					nestedCount += env.AccessService.TotalCount + env.HostService.TotalCount
				}
				count = max(count, nestedCount)
			}
			if count > 0 {
				key := scope{resourceType, region.Region}
				counts[key] = max(counts[key], count)
			}
		}
		return nil
	}
	for _, resource := range task.BindResourceResult {
		if err := add(strings.ToLower(resource.ResourceType), resource.BindResourceRegionResult); err != nil {
			return nil, err
		}
	}

	// The count endpoint documents fewer products than the detail endpoint.
	// Totals are per product and region, so the first page is enough for scopes.
	var details map[string]json.RawMessage
	params := struct{ TaskId, Limit, Offset string }{task.TaskId, "1", "0"}
	if err := call(ctx, "DescribeCertificateBindResourceTaskDetail", params, &details); err != nil {
		return nil, err
	}
	if string(details["Status"]) != "1" {
		return nil, fmt.Errorf("binding task detail is unavailable (status %s)", details["Status"])
	}
	for _, field := range slices.Sorted(maps.Keys(details)) {
		switch field {
		case "RequestId", "CacheTime", "Status":
			continue
		}
		var regions []boundResourceRegion
		if err := json.Unmarshal(details[field], &regions); err != nil {
			return nil, fmt.Errorf("read binding task detail for %s: %w", field, err)
		}
		if err := add(strings.ToLower(field), regions); err != nil {
			return nil, err
		}
	}
	var bindings []boundResource
	for key, count := range counts {
		bindings = append(bindings, boundResource{key.resourceType, key.region, count})
	}
	slices.SortFunc(bindings, func(a, b boundResource) int {
		return cmp.Or(cmp.Compare(a.ResourceType, b.ResourceType), cmp.Compare(a.Region, b.Region))
	})
	return bindings, nil
}

func startCertificateUpdate(ctx context.Context, call apiCall, request certificateUpdate) (int64, error) {
	for {
		var response struct{ DeployRecordId *int64 }
		if err := call(ctx, "UpdateCertificateInstance", request, &response); err != nil {
			return 0, err
		}
		if response.DeployRecordId == nil || *response.DeployRecordId < 0 {
			return 0, errors.New("update response has no valid deployment record ID")
		}
		if *response.DeployRecordId > 0 {
			return *response.DeployRecordId, nil
		}
		if err := waitForDeploymentPoll(ctx); err != nil {
			return 0, err
		}
	}
}

type certificateUpdateRecord struct {
	Id         int64
	CertId     string
	OldCertId  string
	Status     *int
	ErrorMsg   string
	InstanceId string
	ListenerId string
	Region     string
	Domains    []string
}

type certificateUpdatePage struct {
	TotalCount        int
	FailedTotalCount  int
	RunningTotalCount int
	PendingTotalCount int
	RecordDetailList  []struct {
		ResourceType string
		List         []certificateUpdateRecord
	}
}

func waitForCertificateUpdate(ctx context.Context, call apiCall, recordID int64, oldID, newID string) error {
	for {
		finished, err := readCertificateUpdate(ctx, call, recordID, oldID, newID)
		if finished || err != nil {
			return err
		}
		if err := waitForDeploymentPoll(ctx); err != nil {
			return err
		}
	}
}

func readCertificateUpdate(ctx context.Context, call apiCall, recordID int64, oldID, newID string) (bool, error) {
	var failures []error
	var total, successful, reportedFailures int
	seen := make(map[int64]struct{})
	for offset := 0; ; {
		var page certificateUpdatePage
		params := struct{ DeployRecordId, Limit, Offset string }{
			strconv.FormatInt(recordID, 10), strconv.Itoa(deploymentPageSize), strconv.Itoa(offset),
		}
		if err := call(ctx, "DescribeHostUpdateRecordDetail", params, &page); err != nil {
			return false, err
		}
		if page.TotalCount < 0 {
			return false, errors.New("deployment record returned an invalid detail count")
		}
		if (page.TotalCount == 0 && offset == 0) || page.PendingTotalCount > 0 || page.RunningTotalCount > 0 {
			return false, nil
		}
		total = max(total, page.TotalCount)
		reportedFailures = max(reportedFailures, page.FailedTotalCount)
		countBeforePage := len(seen)
		for _, group := range page.RecordDetailList {
			for _, record := range group.List {
				if record.Status == nil || record.Id <= 0 {
					return false, errors.New("deployment record detail is missing its ID or status")
				}
				if *record.Status == 0 || *record.Status == 3 {
					return false, nil
				}
				noResources := *record.Status == 6 && record.OldCertId == "" && record.CertId == ""
				if !noResources && (record.OldCertId != oldID || record.CertId != newID) {
					return false, fmt.Errorf("deployment detail %d belongs to certificate migration %s to %s", record.Id, record.OldCertId, record.CertId)
				}
				if _, alreadySeen := seen[record.Id]; alreadySeen {
					continue
				}
				seen[record.Id] = struct{}{}
				switch *record.Status {
				case 1:
					successful++
				case 6:
					// Confirm the old certificate's bindings independently after the task.
				default:
					resource := strings.Join(record.Domains, ",")
					resource = cmp.Or(record.ListenerId, record.InstanceId, resource, "unknown instance")
					failures = append(failures, fmt.Errorf("%s %s (%s), detail %d status %d: %s", group.ResourceType, resource, record.Region, record.Id, *record.Status, record.ErrorMsg))
				}
			}
		}
		if len(seen) >= total {
			break
		}
		newCount := len(seen) - countBeforePage
		if newCount == 0 {
			return false, fmt.Errorf("deployment record is incomplete: received %d of %d details", len(seen), total)
		}
		offset += min(deploymentPageSize, newCount)
	}
	if len(failures) > 0 || reportedFailures > 0 {
		failures = append([]error{fmt.Errorf("updated %d resources, %d failed", successful, max(len(failures), reportedFailures))}, failures...)
		return true, errors.Join(failures...)
	}
	return true, nil
}

func waitForDeploymentPoll(ctx context.Context) error {
	timer := time.NewTimer(deploymentPollInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
