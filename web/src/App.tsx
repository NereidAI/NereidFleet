// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { Route, Routes } from "react-router-dom";

import AppLayout from "./components/AppLayout";
import RequireAuth from "./components/RequireAuth";
import DashboardPage from "./pages/DashboardPage";
import DevicesPage from "./pages/DevicesPage";
import HelpCenterPage from "./pages/HelpCenterPage";
import JobsPage from "./pages/JobsPage";
import LoginPage from "./pages/LoginPage";
import NotFoundPage from "./pages/NotFoundPage";
import ProfilePage from "./pages/ProfilePage";
import SettingsPage from "./pages/SettingsPage";
import WorkSetsPage from "./pages/WorkSetsPage";

/** Route table: layout shell wraps all product pages. */
export default function App() {
  return (
    <Routes>
      <Route
        element={
          <RequireAuth>
            <AppLayout />
          </RequireAuth>
        }
      >
        <Route path="/" element={<DashboardPage />} />
        <Route path="/dashboard" element={<DashboardPage />} />
        <Route path="/devices" element={<DevicesPage />} />
        <Route path="/jobs" element={<JobsPage />} />
        <Route path="/work-sets" element={<WorkSetsPage />} />
        <Route path="/profile" element={<ProfilePage />} />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/help" element={<HelpCenterPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Route>
      <Route path="/auth/login" element={<LoginPage />} />
    </Routes>
  );
}
