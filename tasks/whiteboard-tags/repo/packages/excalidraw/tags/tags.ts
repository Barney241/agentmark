import { newElementWith } from "@excalidraw/element";

import type { ExcalidrawElement } from "@excalidraw/element/types";

export type TagSummary = { tag: string; count: number };

export const normalizeTag = (raw: string) => raw.trim();

export const getElementTags = (element: ExcalidrawElement): string[] => {
  const tags = element.customData?.tags;
  return Array.isArray(tags) ? tags : [];
};

export const getTagSummary = (
  elements: readonly ExcalidrawElement[],
): TagSummary[] => {
  const counts = new Map<string, number>();

  for (const element of elements) {
    for (const tag of getElementTags(element)) {
      counts.set(tag, (counts.get(tag) ?? 0) + 1);
    }
  }

  return [...counts.entries()]
    .map(([tag, count]) => ({ tag, count }))
    .sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
};

export const withTag = <T extends ExcalidrawElement>(
  element: T,
  rawTag: string,
): T => {
  const tag = normalizeTag(rawTag);
  const tags = getElementTags(element);
  if (!tag || tags.includes(tag)) {
    return element;
  }
  return newElementWith<ExcalidrawElement>(element, {
    customData: { ...element.customData, tags: [...tags, tag] },
  }) as T;
};

export const renameTag = (
  elements: readonly ExcalidrawElement[],
  from: string,
  to: string,
): readonly ExcalidrawElement[] => {
  const target = normalizeTag(to);
  if (!target) {
    return elements;
  }

  for (const element of elements) {
    const tags = getElementTags(element);
    if (tags.includes(from)) {
      element.customData!.tags = tags.map((tag) =>
        tag === from ? target : tag,
      );
    }
  }

  return elements;
};

export const getElementIdsWithTag = (
  elements: readonly ExcalidrawElement[],
  tag: string,
) =>
  elements
    .filter((element) => getElementTags(element).includes(tag))
    .map((element) => element.id);
