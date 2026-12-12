import { act } from "@testing-library/react";

import { CaptureUpdateAction } from "@excalidraw/history";

import {
  actionAddTag,
  actionRemoveTag,
  actionRenameTag,
  actionSelectTag,
} from "../../actions";
import { Excalidraw } from "../../index";
import { getTagSummary, renameTag } from "../../tags/tags";
import { API } from "../helpers/api";
import { Keyboard } from "../helpers/ui";
import { render, unmountComponent } from "../test-utils";

import type { ExcalidrawElement } from "@excalidraw/element/types";

unmountComponent();

const h = window.h;

const tagged = <T extends ExcalidrawElement>(
  element: T,
  tags: string[],
): T => ({
  ...element,
  customData: { tags },
});

const deleted = <T extends ExcalidrawElement>(element: T): T => ({
  ...element,
  isDeleted: true,
});

const tagsOf = (id: string) =>
  h.elements.find((element) => element.id === id)?.customData?.tags ?? [];

const seedHistory = (elements: ExcalidrawElement[]) =>
  API.updateScene({
    elements,
    captureUpdate: CaptureUpdateAction.IMMEDIATELY,
  });

const run = (action: any, value: unknown) =>
  act(() => {
    h.app.actionManager.executeAction(action, "api", value as any);
  });

describe("hidden tag summary", () => {
  beforeEach(async () => {
    await render(<Excalidraw handleKeyboardGlobally={true} />);
    API.setElements([]);
  });

  it("ignores deleted elements", () => {
    const summary = getTagSummary([
      tagged(API.createElement({ type: "rectangle", id: "live" }), ["blocker"]),
      deleted(
        tagged(API.createElement({ type: "rectangle", id: "gone1" }), [
          "blocker",
        ]),
      ),
      deleted(
        tagged(API.createElement({ type: "ellipse", id: "gone2" }), [
          "obsolete",
        ]),
      ),
    ]);

    expect(summary).toEqual([{ tag: "blocker", count: 1 }]);
  });

  it("counts a container and its bound label once", () => {
    const [container, label] = API.createTextContainer();
    const summary = getTagSummary([
      tagged(container, ["blocker"]),
      tagged(label, ["blocker"]),
    ]);

    expect(summary).toEqual([{ tag: "blocker", count: 1 }]);
  });

  it("counts free-standing text", () => {
    const summary = getTagSummary([
      tagged(API.createElement({ type: "text", id: "note" }), ["blocker"]),
      tagged(API.createElement({ type: "rectangle", id: "box" }), ["blocker"]),
    ]);

    expect(summary).toEqual([{ tag: "blocker", count: 2 }]);
  });

  it("treats tags case-insensitively with collapsed whitespace", () => {
    const summary = getTagSummary([
      tagged(API.createElement({ type: "rectangle", id: "a" }), ["Blocker"]),
      tagged(API.createElement({ type: "rectangle", id: "b" }), [" blocker "]),
      tagged(API.createElement({ type: "rectangle", id: "c" }), [
        "Needs  Design",
      ]),
    ]);

    expect(summary).toEqual([
      { tag: "blocker", count: 2 },
      { tag: "needs design", count: 1 },
    ]);
  });

  it("counts an element once per tag even with legacy duplicates", () => {
    const summary = getTagSummary([
      tagged(API.createElement({ type: "rectangle", id: "a" }), [
        "blocker",
        "Blocker",
      ]),
    ]);

    expect(summary).toEqual([{ tag: "blocker", count: 1 }]);
  });

  it("sorts by count, then by name", () => {
    const summary = getTagSummary([
      tagged(API.createElement({ type: "rectangle", id: "a" }), [
        "zeta",
        "alpha",
      ]),
      tagged(API.createElement({ type: "rectangle", id: "b" }), ["zeta"]),
      tagged(API.createElement({ type: "rectangle", id: "c" }), ["beta"]),
    ]);

    expect(summary).toEqual([
      { tag: "zeta", count: 2 },
      { tag: "alpha", count: 1 },
      { tag: "beta", count: 1 },
    ]);
  });
});

describe("hidden tag rename", () => {
  beforeEach(async () => {
    await render(<Excalidraw handleKeyboardGlobally={true} />);
    API.setElements([]);
  });

  it("returns new elements with bumped versions and leaves the input untouched", () => {
    const original = tagged(API.createElement({ type: "rectangle", id: "a" }), [
      "bug",
    ]);
    const untouched = tagged(
      API.createElement({ type: "rectangle", id: "b" }),
      ["other"],
    );

    const [renamed, same] = renameTag([original, untouched], "bug", "defect");

    expect(original.customData?.tags).toEqual(["bug"]);
    expect(renamed.customData?.tags).toEqual(["defect"]);
    expect(renamed.version).toBeGreaterThan(original.version);
    expect(same).toBe(untouched);
  });

  it("merges into an existing tag without duplicates", () => {
    const element = tagged(API.createElement({ type: "rectangle", id: "a" }), [
      "bug",
      "blocker",
    ]);

    const [renamed] = renameTag([element], "bug", "blocker");

    expect(renamed.customData?.tags).toEqual(["blocker"]);
  });

  it("normalizes both the old and the new name", () => {
    const element = tagged(API.createElement({ type: "rectangle", id: "a" }), [
      "blocker",
    ]);

    const [renamed] = renameTag([element], "BLOCKER ", "  Urgent   Fix ");

    expect(renamed.customData?.tags).toEqual(["urgent fix"]);
  });
});

describe("hidden tag actions", () => {
  beforeEach(async () => {
    await render(<Excalidraw handleKeyboardGlobally={true} />);
    API.setElements([]);
  });

  it("renaming through the action can be undone", () => {
    seedHistory([
      tagged(API.createElement({ type: "rectangle", id: "a" }), ["bug"]),
      tagged(API.createElement({ type: "ellipse", id: "b", x: 200 }), ["bug"]),
    ]);

    run(actionRenameTag, { from: "bug", to: "defect" });
    expect(tagsOf("a")).toEqual(["defect"]);
    expect(tagsOf("b")).toEqual(["defect"]);

    Keyboard.undo();
    expect(tagsOf("a")).toEqual(["bug"]);
    expect(tagsOf("b")).toEqual(["bug"]);
  });

  it("renaming through the action bumps element versions for collaborators", () => {
    API.setElements([
      tagged(API.createElement({ type: "rectangle", id: "a" }), ["bug"]),
    ]);
    const before = h.elements[0].version;

    run(actionRenameTag, { from: "bug", to: "defect" });

    expect(h.elements[0].version).toBeGreaterThan(before);
  });

  it("removes a tag everywhere and the removal can be undone", () => {
    seedHistory([
      tagged(API.createElement({ type: "rectangle", id: "a" }), ["bug", "ui"]),
      tagged(API.createElement({ type: "ellipse", id: "b", x: 200 }), ["Bug"]),
      tagged(API.createElement({ type: "diamond", id: "c", x: 400 }), ["ui"]),
    ]);

    run(actionRemoveTag, "bug");
    expect(getTagSummary(h.elements)).toEqual([{ tag: "ui", count: 2 }]);

    Keyboard.undo();
    expect(getTagSummary(h.elements)).toEqual([
      { tag: "bug", count: 2 },
      { tag: "ui", count: 2 },
    ]);
  });

  it("tagging a selected container does not count its label separately", () => {
    const [container, label] = API.createTextContainer();
    API.setElements([container, label]);
    API.setSelectedElements([container]);

    run(actionAddTag, "blocker");

    expect(getTagSummary(h.elements)).toEqual([{ tag: "blocker", count: 1 }]);
  });

  it("adds a tag to every selected element", () => {
    const first = API.createElement({ type: "rectangle", id: "a" });
    const second = API.createElement({ type: "ellipse", id: "b", x: 200 });
    const third = API.createElement({ type: "diamond", id: "c", x: 400 });
    API.setElements([first, second, third]);
    API.setSelectedElements([first, third]);

    run(actionAddTag, "review");

    expect(tagsOf("a")).toEqual(["review"]);
    expect(tagsOf("b")).toEqual([]);
    expect(tagsOf("c")).toEqual(["review"]);
  });

  it("selecting a tag skips deleted elements", () => {
    API.setElements([
      tagged(API.createElement({ type: "rectangle", id: "live" }), ["blocker"]),
      deleted(
        tagged(API.createElement({ type: "rectangle", id: "gone", x: 200 }), [
          "blocker",
        ]),
      ),
    ]);

    run(actionSelectTag, "blocker");

    expect(Object.keys(h.state.selectedElementIds)).toEqual(["live"]);
  });
});
