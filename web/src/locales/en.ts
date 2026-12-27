// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// English UI strings (default language).
export default {
  nav: {
    dashboard: "Dashboard",
    devices: "Devices",
    jobs: "Jobs",
    workSets: "Work Sets",
    profile: "Profile",
    settings: "Settings",
    help: "Help",
    signOut: "Sign out",
    signIn: "Sign in",
  },
  common: {
    version: "Version",
    search: "Search",
    backend: "Backend",
    online: "online",
    offline: "offline",
    yes: "yes",
    no: "no",
    expand: "Expand",
    collapse: "Collapse",
    refresh: "Refresh",
    empty: "No data",
    actions: "Actions",
    total: "{{total}} items",
    all: "All",
  },
  pages: {
    login: {
      title: "Sign in to NereidFleet",
      body:
        "NereidSphere is the only login surface for the suite. Fleet exchanges a single-use NS ticket for a local session.",
      button: "Sign in with NereidSphere",
    },
    dashboard: {
      devices: "Devices",
      jobs: "Jobs",
      workSets: "Work Sets",
      liveDevices: "Online devices",
      recentJobs: "Recent jobs",
    },
    devices: {
      id: "ID",
      name: "Name",
      class: "Class",
      zone: "Zone",
      status: "Status",
      battery: "Battery",
      capabilities: "Capabilities",
      enabled: "Enabled",
      empty: "No devices registered",
      searchPlaceholder: "Search devices by id, name, zone or capability",
      filterClass: "Class",
      filterStatus: "Status",
      filterZone: "Zone",
    },
    jobs: {
      createTitle: "Create job",
      jobType: "Job type",
      robot: "Robot",
      params: "Params (JSON)",
      paramsHint: "Parameters are validated against the JobType schema.",
      create: "Create job",
      id: "ID",
      state: "State",
      type: "Type",
      target: "Target",
      created: "Created",
      cancel: "Cancel",
      cancelRequested: "Cancel requested",
      empty: "No jobs",
      createdOk: "Job created",
      cancelOk: "Cancellation requested",
      failed: "Request failed",
      searchPlaceholder: "Search jobs by id, type or target robot",
      filterState: "State",
      filterType: "Type",
    },
    workSets: {
      createTitle: "Create work set",
      name: "Name",
      destination: "Destination",
      minBattery: "Min battery %",
      requiredCapabilities: "Required capabilities",
      addItem: "Add item",
      removeItem: "Remove",
      create: "Allocate work set",
      id: "ID",
      state: "State",
      allocator: "Allocator",
      selected: "Selected device",
      jobs: "Jobs",
      candidates: "Candidates",
      score: "Score",
      reasons: "Reject reasons",
      empty: "No work sets",
      createdOk: "Work set allocated",
      failed: "Allocation failed",
      item: "Item",
      searchPlaceholder: "Search work sets by id, name or selected device",
      filterState: "State",
    },
    profile: {
      subject: "Subject (sub)",
      email: "Email",
      username: "Username",
      name: "Name",
      roles: "Roles",
      authMode: "Auth mode",
    },
    settings: {
      authMode: "Auth mode",
      backend: "Backend",
      version: "Version",
      sso: "SSO",
      ssoBody:
        "NereidSphere ticket mode (mode 1). Configure with SSO_MODE=ns, NS_BASE_URL, NS_CLIENT_ID, NS_CLIENT_SECRET and NEREIDFLEET_SESSION_SECRET.",
      language: "Language",
      languageHint: "Language applies immediately and is remembered by this browser.",
    },
    help: {
      searchPlaceholder: "Search help…",
      noMatch: "No matching help",
      backToList: "Back to list",
    },
    notFound: {
      title: "404",
      body: "The requested page does not exist.",
      home: "Back to dashboard",
    },
  },
  helpDocs: {
    dashboard: {
      title: "Dashboard",
      body: `# Dashboard

Fleet overview across devices, jobs, and work sets. Counts are read
from the platform ledger; the backend card reflects GET /healthz.

Use the sidebar to open Devices, Jobs, or Work Sets. All authenticated
API requests carry the local HttpOnly session cookie minted from the
NereidSphere ticket.`,
    },
    devices: {
      title: "Devices",
      body: `# Devices

Devices are the canonical fleet ledger entries: class, zone, enabled
flag, battery, last state, capability profiles, and canonical
capabilities. The deterministic allocator filters candidates using
these declared capabilities, snapshots, and active-job load.`,
    },
    jobs: {
      title: "Jobs",
      body: `# Jobs

Create a Job by picking a registered JobType and a robot. The backend
validates parameters against the JobType schema and dispatches the
Goal command. Cancelling a dispatched/running job enters
CANCEL_REQUESTED until an execution event confirms CANCELED.`,
    },
    "work-sets": {
      title: "Work Sets",
      body: `# Work Sets

A WorkSet groups ordered work items allocated by the deterministic
allocator (fleet-allocator/v1.0.0). Each item yields an Assignment
recording the selected device, candidate scores, and stable reject
reasons, plus the created Job. Expand a row to inspect candidates.`,
    },
    sso: {
      title: "SSO / Single Sign-On",
      body: `# SSO (NereidSphere ticket, mode 1)

NereidSphere is the only component that speaks OIDC to NereidIdentity.
Fleet trusts NS tickets:

1. Sign in -> NS /auth/enter/nereidfleet (OIDC login if needed).
2. NS mints a single-use, 30-second, audience-bound ticket.
3. Fleet verifies it server-to-server, optionally JIT-provisions the
   local user, and sets a signed HttpOnly product session cookie.

Fleet never trusts browser-supplied identity headers. Local mode
(SSO_MODE=local) is the development break-glass only.`,
    },
  },
};
