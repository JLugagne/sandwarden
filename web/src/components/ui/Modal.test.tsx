// @vitest-environment jsdom
import { cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Modal } from "./Modal";

afterEach(() => {
  cleanup();
  document.body.style.overflow = "";
});

describe("Modal stack", () => {
  it("closes only the topmost modal on Escape and keeps body scroll locked until all close", () => {
    const closeOuter = vi.fn();
    const closeInner = vi.fn();

    const { rerender, unmount } = render(
      <>
        <Modal open onClose={closeOuter} title="Outer">
          outer body
        </Modal>
        <Modal open onClose={closeInner} title="Inner">
          inner body
        </Modal>
      </>,
    );

    expect(document.body.style.overflow).toBe("hidden");

    fireEvent.keyDown(document, { key: "Escape" });
    expect(closeInner).toHaveBeenCalledTimes(1);
    expect(closeOuter).not.toHaveBeenCalled();

    rerender(
      <>
        <Modal open onClose={closeOuter} title="Outer">
          outer body
        </Modal>
        <Modal open={false} onClose={closeInner} title="Inner">
          inner body
        </Modal>
      </>,
    );

    // Outer is still open so body scroll remains locked.
    expect(document.body.style.overflow).toBe("hidden");

    fireEvent.keyDown(document, { key: "Escape" });
    expect(closeOuter).toHaveBeenCalledTimes(1);

    rerender(
      <>
        <Modal open={false} onClose={closeOuter} title="Outer">
          outer body
        </Modal>
        <Modal open={false} onClose={closeInner} title="Inner">
          inner body
        </Modal>
      </>,
    );

    expect(document.body.style.overflow).toBe("");
    unmount();
  });
});
