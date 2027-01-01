// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";
import { SkillsTab } from "./SkillsTab";

afterEach(cleanup);

describe("SkillsTab", () => {
  it("renders global skills guidance without dead skills-mode badge UI", () => {
    render(
      <MemoryRouter>
        <SkillsTab />
      </MemoryRouter>,
    );

    expect(screen.getByText("Manage global skills")).toBeDefined();
    expect(screen.queryByText("Skills mode")).toBeNull();
  });
});
