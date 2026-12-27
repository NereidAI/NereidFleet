// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/version"
)

const openAPIVersion = "3.1.0"

func (s *Server) serveOpenAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.openAPIDocument())
}

func (s *Server) openAPIDocument() map[string]any {
	return map[string]any{
		"openapi": openAPIVersion,
		"info": map[string]any{
			"title":       "NereidFleet API",
			"version":     version.Version,
			"description": "Business-agnostic robot fleet management surface. JobType parameter schemas are published under components.schemas as JobTypeParams-<name>. POST /v1/jobs accepts X-Tenant-ID (lab default tenant is 'default') and Idempotency-Key; identical replays return 200 and conflicting payloads return 409.",
			"license":     map[string]any{"name": "Apache-2.0", "identifier": "Apache-2.0"},
		},
		"paths":      s.openAPIPaths(),
		"components": map[string]any{"schemas": s.openAPISchemas()},
	}
}

func (s *Server) openAPIPaths() map[string]any {
	paths := make(map[string]any)
	for _, ep := range s.endpoints() {
		pathItem, ok := paths[ep.pattern].(map[string]any)
		if !ok {
			pathItem = map[string]any{}
			paths[ep.pattern] = pathItem
		}
		operation := map[string]any{
			"operationId": ep.operationID,
			"summary":     ep.summary,
			"tags":        []string{ep.tag},
			"responses":   s.openAPIResponses(ep),
		}
		if params := pathParameters(ep.pattern); len(params) > 0 {
			operation["parameters"] = params
		}
		if ep.requestRef != "" {
			operation["requestBody"] = map[string]any{
				"required": true,
				"content":  jsonContent(schemaRef(ep.requestRef)),
			}
		}
		pathItem[strings.ToLower(ep.method)] = operation
	}
	return paths
}

func (s *Server) openAPIResponses(ep endpoint) map[string]any {
	responses := map[string]any{}
	successSchema := map[string]any{"type": "object"}
	if ep.responseRef != "" {
		successSchema = schemaRef(ep.responseRef)
		if ep.responseArray {
			successSchema = arraySchema(schemaRef(ep.responseRef))
		}
	}
	if ep.responseRef == "" && ep.status/100 == 3 {
		responses[strconv.Itoa(ep.status)] = map[string]any{
			"description": "Redirect",
		}
	} else {
		responses[strconv.Itoa(ep.status)] = map[string]any{
			"description": "Success",
			"content":     jsonContent(successSchema),
		}
	}
	for _, status := range ep.extraSuccessStatuses {
		responses[strconv.Itoa(status)] = map[string]any{
			"description": "Success",
			"content":     jsonContent(successSchema),
		}
	}
	for _, code := range ep.errorStatuses {
		responses[strconv.Itoa(code)] = map[string]any{
			"description": http.StatusText(code),
			"content":     jsonContent(schemaRef("Error")),
		}
	}
	return responses
}

func (s *Server) openAPISchemas() map[string]any {
	schemas := map[string]any{
		"Error": objectSchema(
			map[string]any{
				"error":      stringSchema(),
				"assignment": schemaRef("Assignment"),
				"work_set":   schemaRef("WorkSet"),
			},
			[]string{"error"}, false,
		),
		"Health": objectSchema(
			map[string]any{"status": stringSchema()},
			[]string{"status"}, false,
		),
		"AuthIdentity": objectSchema(map[string]any{
			"sub":                stringSchema(),
			"email":              stringSchema(),
			"name":               stringSchema(),
			"preferred_username": stringSchema(),
			"roles":              arraySchema(stringSchema()),
			"mode":               enumSchema(stringValues("local", "ns")),
		}, []string{"sub", "email", "name", "preferred_username", "roles", "mode"}, false),
		"Robot": objectSchema(map[string]any{
			"id":    stringSchema(),
			"name":  stringSchema(),
			"class": enumSchema(stringValues(domain.ClassWheeled, domain.ClassQuadruped, domain.ClassWheelLeg, domain.ClassArm, domain.ClassHumanoid)),
			"capabilities": arraySchema(enumSchema(stringValues(
				domain.ProfileRobotBase, domain.ProfileRobotNav, domain.ProfileRobotCamera,
				domain.ProfileRobotLegged, domain.ProfileRobotArm, domain.ProfileRobotHumanoid,
			))),
			"link_device_id": stringSchema(),
		}, []string{"id", "name", "class", "capabilities", "link_device_id"}, false),
		"RobotSnapshot": objectSchema(map[string]any{
			"link_device_id":  stringSchema(),
			"online":          map[string]any{"type": "boolean"},
			"battery_percent": map[string]any{"type": "integer", "format": "int32"},
			"state":           stringSchema(),
			"mode":            map[string]any{"type": "integer", "format": "int32"},
		}, []string{"link_device_id", "online", "battery_percent", "state", "mode"}, false),
		"Job": objectSchema(map[string]any{
			"id":        stringSchema(),
			"tenant_id": stringSchema(),
			"type":      stringSchema(),
			"state": enumSchema(stringValues(
				domain.JobPending, domain.JobDispatched, domain.JobRunning,
				domain.JobCancelRequested, domain.JobSucceeded, domain.JobFailed,
				domain.JobCanceled, domain.JobTimeout,
			)),
			"target_robot":        stringSchema(),
			"params":              map[string]any{"type": "object"},
			"link_command_id":     stringSchema(),
			"work_request_id":     stringSchema(),
			"work_set_id":         stringSchema(),
			"mission_id":          stringSchema(),
			"mission_hash":        stringSchema(),
			"attempt":             map[string]any{"type": "integer"},
			"max_attempts":        map[string]any{"type": "integer"},
			"result_code":         stringSchema(),
			"result_detail":       stringSchema(),
			"correlation":         map[string]any{"type": "object", "additionalProperties": stringSchema()},
			"idempotency_key":     stringSchema(),
			"cancel_requested_at": map[string]any{"type": "string", "format": "date-time"},
			"cancel_command_id":   stringSchema(),
			"deadline_at":         map[string]any{"type": "string", "format": "date-time"},
			"assigned_at":         map[string]any{"type": "string", "format": "date-time"},
			"created_at":          map[string]any{"type": "string", "format": "date-time"},
			"updated_at":          map[string]any{"type": "string", "format": "date-time"},
		}, []string{"id", "type", "state", "target_robot", "created_at", "updated_at"}, false),
		"CreateJobRequest": objectSchema(map[string]any{
			"tenant_id":       stringSchema(),
			"idempotency_key": stringSchema(),
			"type":            stringSchema(),
			"robot_id":        stringSchema(),
			"params":          map[string]any{"type": "object", "description": "Validated against the JobType's published parameter schema."},
			"session_id":      stringSchema(),
			"run_id":          stringSchema(),
			"work_request_id": stringSchema(),
			"work_set_id":     stringSchema(),
			"mission_id":      stringSchema(),
			"mission_hash":    stringSchema(),
			"plan_id":         stringSchema(),
			"max_attempts":    map[string]any{"type": "integer"},
			"deadline_at":     map[string]any{"type": "string", "format": "date-time"},
		}, []string{"type", "robot_id"}, false),
		"JobType": objectSchema(map[string]any{
			"name":            stringSchema(),
			"description":     stringSchema(),
			"require_profile": stringSchema(),
			"schema":          map[string]any{"type": "object"},
		}, []string{"name"}, false),
		"SweepResult": objectSchema(map[string]any{
			"swept": arraySchema(schemaRef("Job")),
			"count": map[string]any{"type": "integer"},
		}, []string{"swept", "count"}, false),
		"ReconcileRequest": objectSchema(map[string]any{
			"job_id":      stringSchema(),
			"goal_status": stringSchema(),
		}, []string{"job_id", "goal_status"}, false),
		"EventSource": objectSchema(map[string]any{
			"product":   stringSchema(),
			"device_id": stringSchema(),
			"edge_id":   stringSchema(),
		}, nil, false),
		"IngestEvent": objectSchema(map[string]any{
			"event_version":  stringSchema(),
			"event_id":       stringSchema(),
			"event_type":     stringSchema(),
			"occurred_at":    map[string]any{"type": "string", "format": "date-time"},
			"source":         schemaRef("EventSource"),
			"tenant_id":      stringSchema(),
			"correlation":    map[string]any{"type": "object", "additionalProperties": stringSchema()},
			"job_id":         stringSchema(),
			"mission_id":     stringSchema(),
			"seq":            map[string]any{"type": "integer", "format": "int64"},
			"state":          stringSchema(),
			"step_id":        stringSchema(),
			"capability":     stringSchema(),
			"canonical_hash": stringSchema(),
			"risk":           stringSchema(),
			"result":         map[string]any{"type": "object"},
			"error":          map[string]any{"type": "object", "nullable": true},
			"artifact_refs":  arraySchema(stringSchema()),
		}, []string{"event_version", "event_id", "event_type", "seq"}, false),
		"GeoPoint":                 geoPointSchema(),
		"Pose":                     poseSchema(),
		"DeviceCapability":         deviceCapabilitySchema(),
		"Device":                   deviceSchema(),
		"DeviceSnapshot":           deviceSnapshotSchema(),
		"CreateDeviceRequest":      createDeviceRequestSchema(),
		"AllocationRequest":        allocationRequestSchema(),
		"CandidateMetrics":         candidateMetricsSchema(),
		"Candidate":                candidateSchema(),
		"Assignment":               assignmentSchema(),
		"WorkRequest":              workRequestSchema(),
		"CreateWorkRequestRequest": createWorkRequestRequestSchema(),
		"CreateWorkSetRequest":     createWorkSetRequestSchema(),
		"WorkSet":                  workSetSchema(),
	}
	for _, t := range s.jobs.ListTypes() {
		if t.Schema == nil {
			continue
		}
		schemas["JobTypeParams-"+sanitizeSchemaName(t.Name)] = t.Schema
	}
	return schemas
}

func geoPointSchema() map[string]any {
	return objectSchema(map[string]any{
		"latitude":  map[string]any{"type": "number"},
		"longitude": map[string]any{"type": "number"},
	}, []string{"latitude", "longitude"}, false)
}

func poseSchema() map[string]any {
	return objectSchema(map[string]any{
		"x":     map[string]any{"type": "number"},
		"y":     map[string]any{"type": "number"},
		"theta": map[string]any{"type": "number"},
		"frame": stringSchema(),
	}, []string{"x", "y", "theta"}, false)
}

func deviceCapabilitySchema() map[string]any {
	return objectSchema(map[string]any{
		"id":          stringSchema(),
		"kind":        stringSchema(),
		"adapter_ref": stringSchema(),
		"details":     map[string]any{"type": "object"},
		"updated_at":  map[string]any{"type": "string", "format": "date-time"},
	}, []string{"id", "kind"}, false)
}

func deviceProperties() map[string]any {
	return map[string]any{
		"id":                  stringSchema(),
		"tenant_id":           stringSchema(),
		"link_device_id":      stringSchema(),
		"name":                stringSchema(),
		"class":               enumSchema(stringValues(domain.ClassWheeled, domain.ClassQuadruped, domain.ClassWheelLeg, domain.ClassArm, domain.ClassHumanoid)),
		"enabled":             map[string]any{"type": "boolean"},
		"zone":                stringSchema(),
		"location":            schemaRef("GeoPoint"),
		"capability_profiles": arraySchema(stringSchema()),
		"capabilities":        arraySchema(schemaRef("DeviceCapability")),
		"health_ready":        map[string]any{"type": "boolean"},
		"available_from":      map[string]any{"type": "string", "format": "date-time"},
		"available_until":     map[string]any{"type": "string", "format": "date-time"},
		"online":              map[string]any{"type": "boolean"},
		"battery_pct":         map[string]any{"type": "integer"},
		"last_state":          stringSchema(),
		"last_snapshot_at":    map[string]any{"type": "string", "format": "date-time"},
		"metadata":            map[string]any{"type": "object", "additionalProperties": stringSchema()},
		"created_at":          map[string]any{"type": "string", "format": "date-time"},
		"updated_at":          map[string]any{"type": "string", "format": "date-time"},
	}
}

func deviceSchema() map[string]any {
	return objectSchema(deviceProperties(), []string{
		"id", "link_device_id", "name", "class", "enabled",
		"capability_profiles", "capabilities", "online", "battery_pct",
		"created_at", "updated_at",
	}, false)
}

func createDeviceRequestSchema() map[string]any {
	props := deviceProperties()
	delete(props, "created_at")
	delete(props, "updated_at")
	return objectSchema(props, []string{"id", "link_device_id", "name", "class", "enabled"}, false)
}

func deviceSnapshotSchema() map[string]any {
	return objectSchema(map[string]any{
		"device_id":   stringSchema(),
		"online":      map[string]any{"type": "boolean"},
		"battery_pct": map[string]any{"type": "integer"},
		"state":       stringSchema(),
		"charging":    map[string]any{"type": "boolean"},
		"pose":        schemaRef("Pose"),
		"location":    schemaRef("GeoPoint"),
		"telemetry":   map[string]any{"type": "object"},
		"observed_at": map[string]any{"type": "string", "format": "date-time"},
		"received_at": map[string]any{"type": "string", "format": "date-time"},
	}, []string{"device_id", "online", "battery_pct", "state", "observed_at", "received_at"}, false)
}

func allocationRequestSchema() map[string]any {
	return objectSchema(map[string]any{
		"tenant_id":                  stringSchema(),
		"work_request_id":            stringSchema(),
		"work_set_id":                stringSchema(),
		"job_id":                     stringSchema(),
		"assignment_id":              stringSchema(),
		"required_capabilities":      arraySchema(stringSchema()),
		"required_profiles":          arraySchema(stringSchema()),
		"zone":                       stringSchema(),
		"target_location":            schemaRef("GeoPoint"),
		"target_pose":                schemaRef("Pose"),
		"min_battery_pct":            map[string]any{"type": "integer"},
		"charging_override":          map[string]any{"type": "boolean"},
		"max_snapshot_age_seconds":   map[string]any{"type": "integer"},
		"require_healthy":            map[string]any{"type": "boolean"},
		"allow_concurrent":           map[string]any{"type": "boolean"},
		"max_active_jobs_per_device": map[string]any{"type": "integer"},
		"window_start":               map[string]any{"type": "string", "format": "date-time"},
		"window_end":                 map[string]any{"type": "string", "format": "date-time"},
	}, nil, false)
}

func candidateMetricsSchema() map[string]any {
	return objectSchema(map[string]any{
		"snapshot_age_seconds":      map[string]any{"type": "number"},
		"battery_pct":               map[string]any{"type": "integer"},
		"battery_headroom_pct":      map[string]any{"type": "integer"},
		"required_capability_count": map[string]any{"type": "integer"},
		"matched_capability_count":  map[string]any{"type": "integer"},
		"missing_capabilities":      arraySchema(stringSchema()),
		"active_job_count":          map[string]any{"type": "integer"},
		"capability_score":          map[string]any{"type": "number"},
		"battery_score":             map[string]any{"type": "number"},
		"load_score":                map[string]any{"type": "number"},
		"freshness_score":           map[string]any{"type": "number"},
		"proximity_score":           map[string]any{"type": "number"},
		"distance_m":                map[string]any{"type": "number"},
		"score":                     map[string]any{"type": "number"},
	}, nil, false)
}

func candidateSchema() map[string]any {
	return objectSchema(map[string]any{
		"device_id":      stringSchema(),
		"accepted":       map[string]any{"type": "boolean"},
		"score":          map[string]any{"type": "number"},
		"metrics":        schemaRef("CandidateMetrics"),
		"reject_reasons": arraySchema(stringSchema()),
	}, []string{"device_id", "accepted", "score", "metrics", "reject_reasons"}, false)
}

func assignmentSchema() map[string]any {
	return objectSchema(map[string]any{
		"id":                 stringSchema(),
		"tenant_id":          stringSchema(),
		"work_set_id":        stringSchema(),
		"work_request_id":    stringSchema(),
		"job_id":             stringSchema(),
		"allocator_version":  stringSchema(),
		"selected_device_id": stringSchema(),
		"candidates":         arraySchema(schemaRef("Candidate")),
		"constraints":        schemaRef("AllocationRequest"),
		"created_at":         map[string]any{"type": "string", "format": "date-time"},
	}, []string{"id", "allocator_version", "candidates", "constraints", "created_at"}, false)
}

func workRequestSchema() map[string]any {
	return objectSchema(map[string]any{
		"id":              stringSchema(),
		"tenant_id":       stringSchema(),
		"application_id":  stringSchema(),
		"idempotency_key": stringSchema(),
		"correlation":     map[string]any{"type": "object", "additionalProperties": stringSchema()},
		"intent_summary":  stringSchema(),
		"desired":         map[string]any{"type": "object"},
		"constraints":     schemaRef("AllocationRequest"),
		"status":          stringSchema(),
		"created_at":      map[string]any{"type": "string", "format": "date-time"},
		"updated_at":      map[string]any{"type": "string", "format": "date-time"},
	}, []string{"id", "intent_summary", "correlation", "desired", "constraints", "status", "created_at", "updated_at"}, false)
}

func createWorkRequestRequestSchema() map[string]any {
	return objectSchema(map[string]any{
		"tenant_id":       stringSchema(),
		"application_id":  stringSchema(),
		"idempotency_key": stringSchema(),
		"intent_summary":  stringSchema(),
		"status":          stringSchema(),
		"correlation":     map[string]any{"type": "object", "additionalProperties": stringSchema()},
		"desired":         map[string]any{"type": "object"},
		"constraints":     schemaRef("AllocationRequest"),
	}, []string{"intent_summary"}, false)
}

func createWorkSetRequestSchema() map[string]any {
	itemSchema := objectSchema(map[string]any{
		"sequence":     map[string]any{"type": "integer"},
		"job_type":     stringSchema(),
		"params":       map[string]any{"type": "object"},
		"mission_id":   stringSchema(),
		"mission_hash": stringSchema(),
		"plan_id":      stringSchema(),
		"max_attempts": map[string]any{"type": "integer"},
		"deadline_at":  map[string]any{"type": "string", "format": "date-time"},
		"allocation":   schemaRef("AllocationRequest"),
	}, []string{"sequence", "job_type", "allocation"}, false)
	return objectSchema(map[string]any{
		"tenant_id":       stringSchema(),
		"work_request_id": stringSchema(),
		"name":            stringSchema(),
		"objective":       map[string]any{"type": "object"},
		"correlation":     map[string]any{"type": "object", "additionalProperties": stringSchema()},
		"idempotency_key": stringSchema(),
		"items":           arraySchema(itemSchema),
	}, []string{"name", "items"}, false)
}

func workSetSchema() map[string]any {
	return objectSchema(map[string]any{
		"id":                stringSchema(),
		"tenant_id":         stringSchema(),
		"work_request_id":   stringSchema(),
		"name":              stringSchema(),
		"objective":         map[string]any{"type": "object"},
		"correlation":       map[string]any{"type": "object", "additionalProperties": stringSchema()},
		"aggregate_state":   stringSchema(),
		"replanning_epoch":  map[string]any{"type": "integer"},
		"allocator_version": stringSchema(),
		"idempotency_key":   stringSchema(),
		"assignments":       arraySchema(schemaRef("Assignment")),
		"jobs":              arraySchema(schemaRef("Job")),
		"created_at":        map[string]any{"type": "string", "format": "date-time"},
		"updated_at":        map[string]any{"type": "string", "format": "date-time"},
	}, []string{"id", "name", "aggregate_state", "allocator_version", "assignments", "jobs", "created_at", "updated_at"}, false)
}

func pathParameters(pattern string) []any {
	var params []any
	rest := pattern
	for {
		start := strings.IndexByte(rest, '{')
		if start < 0 {
			return params
		}
		rest = rest[start+1:]
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			return params
		}
		name := rest[:end]
		rest = rest[end+1:]
		params = append(params, map[string]any{
			"name":     name,
			"in":       "path",
			"required": true,
			"schema":   stringSchema(),
		})
	}
}

func jsonContent(schema map[string]any) map[string]any {
	return map[string]any{
		"application/json": map[string]any{"schema": schema},
	}
}

func schemaRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

func arraySchema(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func stringSchema() map[string]any {
	return map[string]any{"type": "string"}
}

func enumSchema(values []any) map[string]any {
	return map[string]any{"type": "string", "enum": values}
}

func objectSchema(properties map[string]any, required []string, additionalProperties bool) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": additionalProperties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringValues[T ~string](values ...T) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		out = append(out, string(v))
	}
	return out
}

// sanitizeSchemaName keeps the codegen-friendly component-name character
// set (letters, digits, '-', '_', '.') and replaces anything else.
func sanitizeSchemaName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
