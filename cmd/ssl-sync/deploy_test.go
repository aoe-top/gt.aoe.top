package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type deploymentAPIStep struct {
	action   string
	request  string
	response string
}

func deploymentAPI(t *testing.T, steps ...deploymentAPIStep) apiCall {
	t.Helper()
	t.Cleanup(func() {
		if len(steps) != 0 {
			t.Errorf("%d calls missing, starting with %s", len(steps), steps[0].action)
		}
	})
	return func(ctx context.Context, action string, request, result any) error {
		t.Helper()
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(steps) == 0 || steps[0].action != action {
			t.Fatalf("unexpected API action %q, remaining actions: %v", action, steps)
		}
		step := steps[0]
		steps = steps[1:]
		encoded, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(step.request), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s request = %s, want %s", action, encoded, step.request)
		}
		return json.Unmarshal([]byte(step.response), result)
	}
}

func bindingAPISteps(taskID, counts, detail string) []deploymentAPIStep {
	return []deploymentAPIStep{
		{"CreateCertificateBindResourceSyncTask", `{"CertificateIds":["old-cert"],"IsCache":0}`, fmt.Sprintf(`{"CertTaskIds":[{"CertId":"old-cert","TaskId":%q}]}`, taskID)},
		{"DescribeCertificateBindResourceTaskResult", fmt.Sprintf(`{"TaskIds":[%q]}`, taskID), fmt.Sprintf(`{"SyncTaskBindResourceResult":[{"TaskId":%q,"BindResourceResult":%s,"Status":1,"Error":null,"CacheTime":"2023-10-12 12:00:00"}]}`, taskID, counts)},
		{"DescribeCertificateBindResourceTaskDetail", fmt.Sprintf(`{"TaskId":%q,"Limit":"1","Offset":"0"}`, taskID), detail},
	}
}

func updateDetailStep(offset int, response string) deploymentAPIStep {
	return deploymentAPIStep{"DescribeHostUpdateRecordDetail", fmt.Sprintf(`{"DeployRecordId":"1763489","Limit":"200","Offset":%q}`, strconv.Itoa(offset)), response}
}

func TestDiscoverBindings(t *testing.T) {
	call := deploymentAPI(t, bindingAPISteps("748599", `[
		{"ResourceType":"clb","BindResourceRegionResult":[{"Region":"ap-guangzhou","TotalCount":120,"Error":""},{"Region":"ap-shanghai","TotalCount":0,"Error":null}]},
		{"ResourceType":"cdn","BindResourceRegionResult":[{"Region":"","TotalCount":2,"Error":""}]}
	]`, `{"CLB":[{"Region":"ap-guangzhou","TotalCount":120,"InstanceList":[{"LoadBalancerId":"lb-xyz"}],"Error":""}],
		"SCF":[{"Region":"ap-shanghai","TotalCount":2,"InstanceList":[{"CertificateId":"old-cert","Region":"ap-shanghai"}],"Error":null}],
		"TCB":[{"Region":"ap-guangzhou","Environments":[{"AccessService":{"TotalCount":3},"HostService":{"TotalCount":2}}],"Error":""}],
		"Status":1,"CacheTime":"2023-10-12 12:00:00","RequestId":"sample-id"}`)...)
	got, err := discoverBindings(t.Context(), call, "old-cert")
	if err != nil {
		t.Fatal(err)
	}
	want := []boundResource{{"cdn", "", 2}, {"clb", "ap-guangzhou", 120}, {"scf", "ap-shanghai", 2}, {"tcb", "ap-guangzhou", 5}}
	if !slices.Equal(got, want) {
		t.Fatalf("bindings = %v, want %v", got, want)
	}
}

func TestMigrateDiscoveryOnly(t *testing.T) {
	for _, tc := range []struct {
		name, newID, counts string
		apply               bool
	}{
		{"dry run", "new-cert", `[{"ResourceType":"teo","BindResourceRegionResult":[{"TotalCount":1}]}]`, false},
		{"same ID", "old-cert", `[{"ResourceType":"teo","BindResourceRegionResult":[{"TotalCount":1}]}]`, true},
		{"no bindings", "new-cert", `[]`, true},
		{"CDN requires its own update", "new-cert", `[{"ResourceType":"cdn","BindResourceRegionResult":[{"TotalCount":1}]}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := deploymentAPI(t, bindingAPISteps("748599", tc.counts, `{"Status":1}`)...)
			if err := migrate(t.Context(), call, "old-cert", tc.newID, tc.apply); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMigrateAsyncAndVerify(t *testing.T) {
	for _, tc := range []struct {
		name, remainingCounts, wantErr string
	}{
		{"CDN still present", `[{"ResourceType":"cdn","BindResourceRegionResult":[{"TotalCount":1}]}]`, ""},
		{"non-CDN binding left", `[{"ResourceType":"clb","BindResourceRegionResult":[{"Region":"ap-shanghai","TotalCount":1}]}]`, "left old bindings: clb/ap-shanghai (1)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				initial := bindingAPISteps("748599", `[
					{"ResourceType":"clb","BindResourceRegionResult":[{"Region":"ap-shanghai","TotalCount":1},{"Region":"ap-guangzhou","TotalCount":1}]},
					{"ResourceType":"teo","BindResourceRegionResult":[{"TotalCount":1}]},
					{"ResourceType":"cdn","BindResourceRegionResult":[{"TotalCount":1}]}
				]`, `{"Status":1}`)
				initial = slices.Insert(initial, 1, deploymentAPIStep{"DescribeCertificateBindResourceTaskResult", `{"TaskIds":["748599"]}`, `{"SyncTaskBindResourceResult":[{"TaskId":"748599","Status":0,"Error":null}]}`})
				update := `{"CertificateId":"new-cert","OldCertificateId":"old-cert","ResourceTypes":["clb","teo"],"ResourceTypesRegions":[{"ResourceType":"clb","Regions":["ap-guangzhou","ap-shanghai"]}]}`
				steps := append(initial,
					deploymentAPIStep{"UpdateCertificateInstance", update, `{"DeployRecordId":0,"DeployStatus":0}`},
					deploymentAPIStep{"UpdateCertificateInstance", update, `{"DeployRecordId":1763489,"DeployStatus":1}`},
					updateDetailStep(0, `{"TotalCount":3,"PendingTotalCount":1,"RunningTotalCount":1,"SuccessTotalCount":1}`),
					updateDetailStep(0, `{"TotalCount":3,"SuccessTotalCount":3,"FailedTotalCount":0,"RunningTotalCount":0,"RecordDetailList":[
						{"ResourceType":"clb","TotalCount":2,"List":[{"Id":1,"CertId":"new-cert","OldCertId":"old-cert","Status":1,"Region":"ap-guangzhou"},{"Id":2,"CertId":"new-cert","OldCertId":"old-cert","Status":1,"Region":"ap-shanghai"}]},
						{"ResourceType":"teo","TotalCount":1,"List":[{"Id":3,"CertId":"new-cert","OldCertId":"old-cert","Status":1}]}
					]}`),
				)
				steps = append(steps, bindingAPISteps("748600", tc.remainingCounts, `{"Status":1}`)...)
				if err := migrate(t.Context(), deploymentAPI(t, steps...), "old-cert", "new-cert", true); tc.wantErr == "" {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("migrate error = %v, want %q", err, tc.wantErr)
				}
			})
		})
	}
}

func TestCertificateUpdateDetailsPaginateBeforeReportingPartialFailure(t *testing.T) {
	var records []string
	for id := 1; id <= deploymentPageSize; id++ {
		records = append(records, fmt.Sprintf(`{"Id":%d,"CertId":"new-cert","OldCertId":"old-cert","Status":1}`, id))
	}
	page1 := fmt.Sprintf(`{"TotalCount":201,"SuccessTotalCount":200,"FailedTotalCount":1,"RecordDetailList":[{"ResourceType":"clb","TotalCount":201,"List":[%s]}]}`, strings.Join(records, ","))
	page2 := `{"TotalCount":201,"SuccessTotalCount":200,"FailedTotalCount":1,"RecordDetailList":[{"ResourceType":"clb","TotalCount":201,
		"List":[{"Id":201,"CertId":"new-cert","OldCertId":"old-cert","Status":2,"ErrorMsg":"domain name does not match","InstanceId":"lb-test","ListenerId":"lbl-test","Region":"ap-shanghai"}]}]}`
	call := deploymentAPI(t, updateDetailStep(0, page1), updateDetailStep(deploymentPageSize, page2))
	err := waitForCertificateUpdate(t.Context(), call, 1763489, "old-cert", "new-cert")
	if err == nil || !strings.Contains(err.Error(), "updated 200 resources, 1 failed") || !strings.Contains(err.Error(), "lbl-test (ap-shanghai), detail 201 status 2: domain name does not match") {
		t.Fatalf("deployment error = %v", err)
	}
}

func TestCertificateUpdateRejectsUnrelatedOrIncompleteRecords(t *testing.T) {
	for _, tc := range []struct {
		name, firstPage, nextPage, wantErr string
	}{
		{"wrong pair", `{"TotalCount":1,"RecordDetailList":[{"ResourceType":"clb","List":[{"Id":1,"CertId":"unrelated-cert","OldCertId":"old-cert","Status":1}]}]}`, "", "belongs to certificate migration old-cert to unrelated-cert"},
		{"incomplete", `{"TotalCount":2,"RecordDetailList":[{"ResourceType":"clb","List":[{"Id":1,"CertId":"new-cert","OldCertId":"old-cert","Status":1}]}]}`, `{"TotalCount":2,"RecordDetailList":[]}`, "received 1 of 2 details"},
		{"rollback", `{"TotalCount":1,"RecordDetailList":[{"ResourceType":"clb","List":[{"Id":1,"CertId":"new-cert","OldCertId":"old-cert","Status":4}]}]}`, "", "0 resources, 1 failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []deploymentAPIStep{updateDetailStep(0, tc.firstPage)}
			if tc.nextPage != "" {
				steps = append(steps, updateDetailStep(1, tc.nextPage))
			}
			err := waitForCertificateUpdate(t.Context(), deploymentAPI(t, steps...), 1763489, "old-cert", "new-cert")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("deployment error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestDiscoveryErrorsPreventUpdates(t *testing.T) {
	for _, tc := range []struct {
		name, response, wantErr string
	}{
		{"task failed", `{"TaskId":"748599","Status":2,"Error":{"Code":"FailedOperation.RoleNotFoundAuthorization","Message":"service role required"}}`, "FailedOperation.RoleNotFoundAuthorization"},
		{"regional query failed", `{"TaskId":"748599","Status":1,"BindResourceResult":[{"ResourceType":"clb","BindResourceRegionResult":[{"Region":"ap-shanghai","TotalCount":0,"Error":"permission denied"}]}]}`, `query clb bindings in region "ap-shanghai": permission denied`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := deploymentAPI(t,
				deploymentAPIStep{"CreateCertificateBindResourceSyncTask", `{"CertificateIds":["old-cert"],"IsCache":0}`, `{"CertTaskIds":[{"CertId":"old-cert","TaskId":"748599"}]}`},
				deploymentAPIStep{"DescribeCertificateBindResourceTaskResult", `{"TaskIds":["748599"]}`, `{"SyncTaskBindResourceResult":[` + tc.response + `]}`},
			)
			err := migrate(t.Context(), call, "old-cert", "new-cert", true)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("migrate error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestCertificateUpdatePollRespectsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		call := deploymentAPI(t, updateDetailStep(0, `{"TotalCount":1,"RecordDetailList":[{"ResourceType":"clb","List":[{"Id":1,"CertId":"new-cert","OldCertId":"old-cert","Status":3}]}]}`))
		err := waitForCertificateUpdate(ctx, call, 1763489, "old-cert", "new-cert")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("poll error = %v, want %v", err, context.DeadlineExceeded)
		}
	})
}
