// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { ComboBox } from "./ComboBox";

afterEach(cleanup);

const options = [
  { value: "sbx/codex:1.0", label: "Codex", description: "Coding agent" },
  { value: "./local/tool", label: "Local tool", description: "My tool" },
];

function Harness({ initial = "" }: { initial?: string }) {
  const [value, setValue] = useState(initial);
  return (
    <>
      <ComboBox id="combo" value={value} onChange={setValue} options={options} />
      <output data-testid="value">{value}</output>
    </>
  );
}

describe("ComboBox", () => {
  it("shows and filters suggestions, and selects one on click", () => {
    render(<Harness />);
    const input = screen.getByRole("combobox");
    fireEvent.focus(input);
    expect(screen.getByRole("option", { name: /Codex/ })).toBeDefined();
    expect(screen.getByRole("option", { name: /Local tool/ })).toBeDefined();

    fireEvent.change(input, { target: { value: "local" } });
    expect(screen.queryByRole("option", { name: /Codex/ })).toBeNull();
    fireEvent.click(screen.getByRole("option", { name: /Local tool/ }));
    expect(screen.getByTestId("value").textContent).toBe("./local/tool");
  });

  it("keeps arbitrary free text and supports keyboard selection", () => {
    render(<Harness />);
    const input = screen.getByRole("combobox");
    fireEvent.change(input, { target: { value: "custom/kit:2" } });
    expect(screen.getByTestId("value").textContent).toBe("custom/kit:2");
    expect(screen.getByText(/Free text is kept/)).toBeDefined();

    fireEvent.change(input, { target: { value: "co" } });
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByTestId("value").textContent).toBe("sbx/codex:1.0");
  });

  it("closes on Escape without changing the free text", () => {
    render(<Harness initial="my/custom" />);
    const input = screen.getByRole("combobox");
    fireEvent.focus(input);
    expect(screen.getByRole("listbox")).toBeDefined();
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByRole("listbox")).toBeNull();
    expect((input as HTMLInputElement).value).toBe("my/custom");
  });
});
