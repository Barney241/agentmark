import { CaptureUpdateAction } from "@excalidraw/history";

import { getElementIdsWithTag, renameTag, withTag } from "../tags/tags";

import { register } from "./register";

export const actionAddTag = register<string>({
  name: "addTag",
  label: "labels.tags.add",
  trackEvent: { category: "element" },
  predicate: (elements, appState, _, app) =>
    app.scene.getSelectedElements(appState).length > 0,
  perform: (elements, appState, tag, app) => {
    if (!tag) {
      return false;
    }

    const selectedIds = new Set(
      app.scene
        .getSelectedElements({
          selectedElementIds: appState.selectedElementIds,
          includeBoundTextElement: true,
        })
        .map((element) => element.id),
    );

    return {
      elements: elements.map((element) =>
        selectedIds.has(element.id) ? withTag(element, tag) : element,
      ),
      appState,
      captureUpdate: CaptureUpdateAction.IMMEDIATELY,
    };
  },
});

export const actionRenameTag = register<{ from: string; to: string }>({
  name: "renameTag",
  label: "labels.tags.rename",
  trackEvent: { category: "element" },
  perform: (elements, appState, value) => {
    if (!value) {
      return false;
    }

    return {
      elements: renameTag(elements, value.from, value.to),
      appState,
      captureUpdate: CaptureUpdateAction.NEVER,
    };
  },
});

export const actionSelectTag = register<string>({
  name: "selectTag",
  label: "labels.tags.select",
  trackEvent: { category: "element" },
  perform: (elements, appState, tag) => {
    if (!tag) {
      return false;
    }

    return {
      appState: {
        ...appState,
        selectedElementIds: Object.fromEntries(
          getElementIdsWithTag(elements, tag).map((id) => [id, true as const]),
        ),
      },
      captureUpdate: CaptureUpdateAction.IMMEDIATELY,
    };
  },
});
