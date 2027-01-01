import { useEffect, useId, useMemo, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { CONTROL_CLASS } from "./Field";
import { IconChevronDown, IconSearch } from "./Icons";

export interface ComboBoxOption {
  value: string;
  label: string;
  description?: string;
  keywords?: string;
}

export interface ComboBoxProps {
  id?: string;
  value: string;
  onChange: (value: string) => void;
  options: ComboBoxOption[];
  placeholder?: string;
  className?: string;
  disabled?: boolean;
  /** Shown when the user typed a value that matches no known option. */
  freeTextHint?: string;
  emptyLabel?: string;
}

/**
 * Editable combobox: suggestions come from options, while any free text is a
 * valid value. Selecting an option writes its value; typing leaves it editable.
 */
export function ComboBox({
  id,
  value,
  onChange,
  options,
  placeholder = "Type or choose…",
  className,
  disabled = false,
  freeTextHint,
  emptyLabel = "No suggestion.",
}: ComboBoxProps) {
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const rootRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const listID = `combo-${useId().replace(/[^a-zA-Z0-9_-]/g, "")}`;

  const filtered = useMemo(() => {
    const trimmed = value.trim();
    const exactMatch = options.some((option) => option.value === trimmed);
    const needle = exactMatch ? "" : trimmed.toLowerCase();
    if (!needle) return options;
    return options.filter((option) =>
      `${option.value} ${option.label} ${option.description ?? ""} ${option.keywords ?? ""}`
        .toLowerCase()
        .includes(needle),
    );
  }, [options, value]);

  useEffect(() => {
    if (!open) return;
    function onPointerDown(event: PointerEvent) {
      const target = event.target as Node | null;
      if (target && rootRef.current?.contains(target)) return;
      setOpen(false);
      setActive(-1);
    }
    document.addEventListener("pointerdown", onPointerDown);
    return () => document.removeEventListener("pointerdown", onPointerDown);
  }, [open]);

  useEffect(() => {
    if (active < 0) return;
    const row = listRef.current?.querySelector<HTMLElement>(`[data-combo-index="${active}"]`);
    row?.scrollIntoView?.({ block: "nearest" });
  }, [active]);

  function choose(option: ComboBoxOption) {
    onChange(option.value);
    setOpen(false);
    setActive(-1);
    inputRef.current?.focus();
  }

  function onKeyDown(event: React.KeyboardEvent<HTMLInputElement>) {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (!open) setOpen(true);
      if (filtered.length > 0) {
        setActive((current) => (current < 0 ? 0 : (current + 1) % filtered.length));
      }
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) setOpen(true);
      if (filtered.length > 0) {
        setActive((current) => (current <= 0 ? filtered.length - 1 : current - 1));
      }
      return;
    }
    if (event.key === "Enter" && open && active >= 0) {
      const option = filtered[active];
      if (option) {
        event.preventDefault();
        choose(option);
      }
      return;
    }
    if (event.key === "Escape") {
      setOpen(false);
      setActive(-1);
    }
  }

  const matchesKnown = filtered.some((option) => option.value === value);

  return (
    <div ref={rootRef} className={cn("relative min-w-0", className)}>
      <div className="relative">
        <IconSearch className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint" />
        <input
          ref={inputRef}
          id={id}
          type="text"
          role="combobox"
          aria-expanded={open}
          aria-controls={listID}
          aria-autocomplete="list"
          autoComplete="off"
          disabled={disabled}
          value={value}
          onChange={(event) => {
            onChange(event.target.value);
            setOpen(true);
            setActive(-1);
          }}
          onFocus={() => {
            setOpen(true);
            setActive(-1);
          }}
          onKeyDown={onKeyDown}
          placeholder={placeholder}
          className={cn(CONTROL_CLASS, "h-8 pr-8 pl-8 font-mono text-xs")}
        />
        <button
          type="button"
          tabIndex={-1}
          aria-label="Show known kits"
          disabled={disabled}
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => {
            setOpen((current) => !current);
            setActive(-1);
            inputRef.current?.focus();
          }}
          className="absolute top-1/2 right-2 -translate-y-1/2 rounded-sm p-0.5 text-faint transition-colors hover:bg-hover hover:text-fg"
        >
          <IconChevronDown className="size-3.5" />
        </button>
      </div>

      {open ? (
        <div
          id={listID}
          ref={listRef}
          role="listbox"
          aria-label="Known kits"
          className="absolute z-30 mt-1 max-h-60 w-full overflow-y-auto rounded-md border border-border bg-surface p-1 shadow-lg"
        >
          {filtered.length === 0 ? (
            <p className="px-2 py-2 text-xs text-muted">
              {value.trim() ? (freeTextHint ?? "Free text is kept as-is.") : emptyLabel}
            </p>
          ) : (
            filtered.map((option, index) => (
              <button
                key={option.value}
                type="button"
                role="option"
                aria-selected={option.value === value}
                data-combo-index={index}
                onMouseDown={(event) => event.preventDefault()}
                onMouseEnter={() => setActive(index)}
                onClick={() => choose(option)}
                className={cn(
                  "flex w-full flex-col gap-0.5 rounded-sm px-2 py-1.5 text-left transition-colors",
                  active === index ? "bg-hover" : "hover:bg-hover/60",
                )}
              >
                <span className="truncate text-sm text-fg">{option.label}</span>
                <span className="truncate font-mono text-2xs text-faint">{option.value}</span>
                {option.description ? (
                  <span className="line-clamp-1 text-2xs text-muted">{option.description}</span>
                ) : null}
              </button>
            ))
          )}
          {filtered.length > 0 && value.trim() && !matchesKnown ? (
            <p className="mt-0.5 border-t border-border px-2 pt-1.5 pb-1 text-2xs text-faint">
              {freeTextHint ?? "Free text is kept as-is."}
            </p>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
