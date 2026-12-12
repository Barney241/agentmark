import { actionRenameTag, actionSelectTag } from "../actions/actionTags";
import { t } from "../i18n";
import { getTagSummary } from "../tags/tags";

import { useApp, useExcalidrawActionManager } from "./App.context";

import "./TagsPanel.scss";

export const TagsPanel = () => {
  const app = useApp();
  const actionManager = useExcalidrawActionManager();
  const summary = getTagSummary(app.scene.getElementsIncludingDeleted());

  if (!summary.length) {
    return (
      <div className="tags-panel tags-panel--empty">
        {t("labels.tags.empty")}
      </div>
    );
  }

  return (
    <ul className="tags-panel">
      {summary.map(({ tag, count }) => (
        <li key={tag} className="tags-panel__item">
          <button
            type="button"
            className="tags-panel__select"
            title={t("labels.tags.select")}
            onClick={() =>
              actionManager.executeAction(actionSelectTag, "ui", tag)
            }
          >
            <span className="tags-panel__name">{tag}</span>
            <span className="tags-panel__count">
              {t("labels.tags.count", { count })}
            </span>
          </button>
          <button
            type="button"
            className="tags-panel__rename"
            title={t("labels.tags.rename")}
            onClick={() => {
              const next = window.prompt(
                t("labels.tags.renamePrompt", { tag }),
                tag,
              );
              if (next) {
                actionManager.executeAction(actionRenameTag, "ui", {
                  from: tag,
                  to: next,
                });
              }
            }}
          >
            {t("labels.tags.rename")}
          </button>
        </li>
      ))}
    </ul>
  );
};
