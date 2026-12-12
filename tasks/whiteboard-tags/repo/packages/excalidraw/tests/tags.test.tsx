import { act } from "@testing-library/react";

import { actionAddTag, actionSelectTag } from "../actions";
import { Excalidraw } from "../index";
import { getTagSummary } from "../tags/tags";

import { API } from "./helpers/api";
import { render, unmountComponent } from "./test-utils";

unmountComponent();

const h = window.h;

const tagged = <T extends object>(element: T, tags: string[]): T => ({
  ...element,
  customData: { tags },
});

describe("tags", () => {
  beforeEach(async () => {
    await render(<Excalidraw handleKeyboardGlobally={true} />);
    API.setElements([]);
  });

  it("adds a tag to the selected elements", () => {
    const first = API.createElement({ type: "rectangle", id: "first" });
    const second = API.createElement({ type: "ellipse", id: "second", x: 200 });
    API.setElements([first, second]);
    API.setSelectedElements([first]);

    act(() => {
      h.app.actionManager.executeAction(actionAddTag, "api", "review");
    });

    expect(getTagSummary(h.elements)).toEqual([{ tag: "review", count: 1 }]);
  });

  it("selects every element carrying a tag", () => {
    API.setElements([
      tagged(API.createElement({ type: "rectangle", id: "a" }), ["review"]),
      API.createElement({ type: "rectangle", id: "b", x: 200 }),
      tagged(API.createElement({ type: "rectangle", id: "c", x: 400 }), [
        "review",
      ]),
    ]);

    act(() => {
      h.app.actionManager.executeAction(actionSelectTag, "api", "review");
    });

    expect(Object.keys(h.state.selectedElementIds).sort()).toEqual(["a", "c"]);
  });
});
