import { render, screen } from "@testing-library/react";
import { describe, expect, test } from "vite-plus/test";
import type { ParamSpec } from "@/api/client";
import { BlockErrors } from "./ConditionBlock";
import { ParamEditor } from "./ParamEditor";

const specs: ParamSpec[] = [
  { name: "years", label: "Years", kind: "number", unit: "years", default: 3, min: 1, max: 20, step: 1 },
  { name: "all_time", label: "All-time high", kind: "bool", unit: "", default: false, min: 0, max: 0, step: 0 },
];

describe("ParamEditor", () => {
  test("with an error id, every control is invalid and described by the errors", () => {
    render(
      <>
        <ParamEditor specs={specs} params={{ years: 3, all_time: false }} onChange={() => {}} errorId="nyh-errors" />
        <BlockErrors id="nyh-errors" errors={["all_time must be a boolean"]} />
      </>,
    );
    for (const control of [screen.getByLabelText(/Years/), screen.getByRole("switch", { name: "All-time high" })]) {
      expect(control).toHaveAttribute("aria-invalid", "true");
      expect(control).toHaveAccessibleDescription("all_time must be a boolean");
    }
  });

  test("without an error id, no control is invalid", () => {
    render(<ParamEditor specs={specs} params={{ years: 3, all_time: false }} onChange={() => {}} />);
    expect(screen.getByLabelText(/Years/)).not.toHaveAttribute("aria-invalid");
    expect(screen.getByRole("switch", { name: "All-time high" })).not.toHaveAttribute("aria-invalid");
  });
});
