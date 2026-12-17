import { useState } from "react";
import type { ParamSpec } from "@/api/client";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import type { ParamValue, ParamValues } from "@/lib/scannerSearch";

/** The pattern's defaults overlaid with the given values: every param has a value. */
export function withDefaults(specs: ParamSpec[], values: ParamValues = {}): ParamValues {
  const out: ParamValues = {};
  for (const s of specs) {
    const v = values[s.name] ?? s.default;
    if (typeof v === "number" || typeof v === "boolean" || typeof v === "string") out[s.name] = v;
  }
  return out;
}

/**
 * Edits a pattern's params from its specs: number inputs with min/max/step and a unit suffix,
 * a switch for bools, a text input for symbols. Ranges are checked by the server.
 */
export function ParamEditor({
  specs,
  params,
  onChange,
  idPrefix = "param",
  errorId,
}: {
  specs: ParamSpec[];
  params: ParamValues;
  onChange: (next: ParamValues) => void;
  /** Keeps input ids unique when a page shows several editors. */
  idPrefix?: string;
  /** The id of the server's errors for these params, if any: the controls are marked invalid and point at them. */
  errorId?: string;
}) {
  const invalid = errorId ? { "aria-invalid": true, "aria-describedby": errorId } : {};
  const set = (name: string, v: ParamValue) => onChange({ ...params, [name]: v });
  if (specs.length === 0) return null;
  return (
    <div className="flex flex-wrap items-end gap-4">
      {specs.map((s) => {
        const id = `${idPrefix}-${s.name}`;
        const value = params[s.name];
        if (s.kind === "bool") {
          const on = value === true;
          return (
            <div key={s.name} className="flex items-center gap-2 text-sm">
              <Switch
                id={id}
                checked={on}
                aria-label={s.label}
                aria-describedby={errorId}
                onChange={(next) => set(s.name, next)}
              />
              <label htmlFor={id}>{s.label}</label>
            </div>
          );
        }
        return (
          <label key={s.name} htmlFor={id} className="flex flex-col gap-1 text-sm">
            <span>
              {s.label}
              {s.unit && !s.label.toLowerCase().includes(s.unit) ? (
                <span className="text-muted-foreground"> ({s.unit})</span>
              ) : null}
            </span>
            {s.kind === "number" ? (
              <NumberInput
                id={id}
                invalid={invalid}
                spec={s}
                value={typeof value === "number" ? value : undefined}
                onChange={(n) => set(s.name, n)}
              />
            ) : (
              <Input
                id={id}
                {...invalid}
                value={typeof value === "string" ? value : ""}
                onChange={(e) => set(s.name, e.target.value)}
                className="w-28"
              />
            )}
          </label>
        );
      })}
    </div>
  );
}

/**
 * A number field that can be cleared while typing a replacement: it keeps its own text and
 * reports only valid numbers. Leaving it empty restores the last valid value; while it is empty
 * it is `required`-invalid, so its form won't submit.
 */
function NumberInput({
  id,
  invalid,
  spec,
  value,
  onChange,
}: {
  id: string;
  invalid: { "aria-invalid"?: boolean; "aria-describedby"?: string };
  spec: ParamSpec;
  value: number | undefined;
  onChange: (n: number) => void;
}) {
  const shown = value === undefined ? "" : String(value);
  const [text, setText] = useState(shown);
  const [synced, setSynced] = useState(shown);
  if (shown !== synced) {
    // The value changed from outside (a new pattern, a restored search): show it.
    setSynced(shown);
    if (Number(text) !== value) setText(shown);
  }
  return (
    <Input
      id={id}
      {...invalid}
      type="number"
      required
      min={spec.min}
      max={spec.max}
      step={spec.step > 0 ? spec.step : "any"}
      value={text}
      onChange={(e) => {
        setText(e.target.value);
        const n = e.target.valueAsNumber;
        if (!Number.isNaN(n)) onChange(n);
      }}
      onBlur={() => {
        if (text.trim() === "" || Number.isNaN(Number(text))) setText(shown);
      }}
      className="w-28"
    />
  );
}
