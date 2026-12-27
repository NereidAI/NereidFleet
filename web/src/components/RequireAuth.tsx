// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useEffect, type ReactNode } from "react";
import { Navigate } from "react-router-dom";

import { useAuth } from "../store/auth";

/** Guards protected routes: without a session, send the user to login. */
export default function RequireAuth({ children }: { children: ReactNode }) {
  const { me, loaded, load } = useAuth();

  useEffect(() => {
    if (!loaded) void load();
  }, [loaded, load]);

  if (!loaded) return null;
  if (!me) return <Navigate to="/auth/login" replace />;
  return <>{children}</>;
}
