// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { create } from "zustand";

import { fetchMe } from "../api/client";
import type { AuthMe } from "../types";

/** Session identity held in the UI; loaded from GET /v1/auth/me. */
interface AuthState {
  me: AuthMe | null;
  loaded: boolean;
  load: () => Promise<void>;
}

export const useAuth = create<AuthState>((set) => ({
  me: null,
  loaded: false,
  load: async () => {
    try {
      set({ me: await fetchMe(), loaded: true });
    } catch {
      set({ me: null, loaded: true });
    }
  },
}));
