package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common"
	tcerr "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/errors"
	tchttp "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/http"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/profile"
)

type apiCall func(context.Context, string, any, any) error

func newAPICall() (apiCall, error) {
	id, key := os.Getenv("TENCENTCLOUD_SECRET_ID"), os.Getenv("TENCENTCLOUD_SECRET_KEY")
	if id == "" || key == "" {
		return nil, errors.New("missing dedicated Tencent Cloud credentials")
	}
	cred := common.NewTokenCredential(id, key, os.Getenv("TENCENTCLOUD_TOKEN"))
	p := profile.NewClientProfile()
	p.HttpProfile.ReqTimeout = 30
	p.RateLimitExceededMaxRetries = 3
	client := common.NewCommonClient(cred, "", p)
	return func(ctx context.Context, action string, params, out any) error {
		service, version := "ssl", "2019-12-05"
		if strings.HasPrefix(action, "cdn.") {
			service, version, action = "cdn", "2018-06-06", strings.TrimPrefix(action, "cdn.")
		}
		request := tchttp.NewCommonRequest(service, version, action)
		request.SetContext(ctx)
		payload, err := json.Marshal(params)
		if err != nil || request.SetActionParameters(payload) != nil {
			return fmt.Errorf("cannot encode %s request", action)
		}
		response := tchttp.NewCommonResponse()
		if err := client.Send(request, response); err != nil {
			var cloudErr *tcerr.TencentCloudSDKError
			if errors.As(err, &cloudErr) {
				return fmt.Errorf("%s: %s (request %s)", action, cloudErr.Code, cloudErr.RequestId)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s: request failed", action)
		}
		var body struct{ Response json.RawMessage }
		if err := json.Unmarshal(response.GetBody(), &body); err != nil || len(body.Response) == 0 {
			return fmt.Errorf("%s: missing response envelope", action)
		}
		if err := json.Unmarshal(body.Response, out); err != nil {
			return fmt.Errorf("%s: %w", action, err)
		}
		return nil
	}, nil
}
