// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// FilterSearchBar renders the shared right-aligned list toolbar: filter
// selects followed by a search input, matching the sibling NereidLink console.

import type { ReactNode } from "react";
import { Input, Select, Space } from "antd";
import { SearchOutlined } from "@ant-design/icons";

export interface FilterOption {
  value: string;
  label: string;
}

export interface FilterField {
  key: string;
  placeholder?: string;
  options: FilterOption[];
  value: string;
  onChange: (value: string) => void;
}

interface FilterSearchBarProps {
  filters?: FilterField[];
  searchValue?: string;
  searchPlaceholder?: string;
  onSearchChange?: (value: string) => void;
  extra?: ReactNode;
}

/** Renders filters and a search input above a list table. */
export default function FilterSearchBar({
  filters,
  searchValue,
  searchPlaceholder,
  onSearchChange,
  extra,
}: FilterSearchBarProps) {
  return (
    <div style={{ display: "flex", justifyContent: "flex-end", marginBottom: 12 }}>
      <Space wrap>
        {extra}
        {filters?.map((filter) => (
          <Select
            key={filter.key}
            allowClear
            showSearch
            optionFilterProp="label"
            filterOption={(input, option) =>
              String(option?.label ?? "")
                .toLowerCase()
                .includes(input.toLowerCase())
            }
            style={{ width: 180 }}
            placeholder={filter.placeholder}
            value={filter.value || undefined}
            onChange={(value) => filter.onChange(value || "")}
            options={filter.options}
          />
        ))}
        {onSearchChange && (
          <Input
            allowClear
            prefix={<SearchOutlined />}
            style={{ width: 280 }}
            placeholder={searchPlaceholder}
            value={searchValue}
            onChange={(event) => onSearchChange(event.target.value)}
          />
        )}
      </Space>
    </div>
  );
}
