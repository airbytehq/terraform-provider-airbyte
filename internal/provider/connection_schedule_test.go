package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	tfTypes "github.com/airbytehq/terraform-provider-airbyte/internal/provider/types"
	"github.com/airbytehq/terraform-provider-airbyte/internal/sdk"
	"github.com/airbytehq/terraform-provider-airbyte/internal/sdk/models/shared"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestConnectionCreateResolvesScheduleState(t *testing.T) {
	basicTiming := "24 hours"
	cronExpression := "0 0 12 * * ?"
	for _, tc := range []struct {
		name        string
		apiSchedule shared.ConnectionScheduleResponse
		plannedType types.String
		plannedZone types.String
		wantZone    types.String
	}{
		{
			name:        "manual",
			apiSchedule: shared.ConnectionScheduleResponse{ScheduleType: shared.ScheduleTypeWithBasicEnumManual},
			plannedType: types.StringValue("manual"),
			plannedZone: types.StringUnknown(),
			wantZone:    types.StringNull(),
		},
		{
			name:        "basic response",
			apiSchedule: shared.ConnectionScheduleResponse{ScheduleType: shared.ScheduleTypeWithBasicEnumBasic, BasicTiming: &basicTiming},
			plannedType: types.StringUnknown(),
			plannedZone: types.StringUnknown(),
			wantZone:    types.StringNull(),
		},
		{
			name:        "cron with configured time zone",
			apiSchedule: shared.ConnectionScheduleResponse{ScheduleType: shared.ScheduleTypeWithBasicEnumCron, CronExpression: &cronExpression},
			plannedType: types.StringValue("cron"),
			plannedZone: types.StringValue("America/New_York"),
			wantZone:    types.StringValue("America/New_York"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			api := shared.ConnectionResponse{
				ConnectionID:  "11111111-1111-1111-1111-111111111111",
				Name:          "example",
				SourceID:      "22222222-2222-2222-2222-222222222222",
				DestinationID: "33333333-3333-3333-3333-333333333333",
				WorkspaceID:   "44444444-4444-4444-4444-444444444444",
				Status:        "active",
				Schedule:      tc.apiSchedule,
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/connections" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(api); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()

			r := &ConnectionResource{client: sdk.New(sdk.WithServerURL(server.URL))}
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			tfType := schemaResp.Schema.Type().TerraformType(ctx)
			state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(tfType, nil)}
			diags := state.Set(ctx, &ConnectionResourceModel{
				Name:          types.StringValue(api.Name),
				SourceID:      types.StringValue(api.SourceID),
				DestinationID: types.StringValue(api.DestinationID),
				Schedule: &tfTypes.AirbyteAPIConnectionSchedule{
					ScheduleType:   tc.plannedType,
					BasicTiming:    types.StringUnknown(),
					CronExpression: types.StringUnknown(),
					CronTimeZone:   tc.plannedZone,
				},
			})
			require.False(t, diags.HasError(), "%v", diags)
			resp := resource.CreateResponse{
				State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(tfType, nil)},
			}
			r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var schedule types.Object
			diags = resp.State.GetAttribute(ctx, path.Root("schedule"), &schedule)
			require.False(t, diags.HasError(), "%v", diags)
			require.True(t, resp.State.Raw.IsFullyKnown(), "applied schedule: %s", schedule)
			require.Equal(t, types.StringValue(string(tc.apiSchedule.ScheduleType)), schedule.Attributes()["schedule_type"])
			require.Equal(t, tc.wantZone, schedule.Attributes()["cron_time_zone"])
		})
	}
}
