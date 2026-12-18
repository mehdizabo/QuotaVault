import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { SettingsTabLabel } from "../search/settingsCatalog";
import {
  highlightMatches,
  searchSettings,
  type DynamicSearchItem,
  type SettingsSearchHit,
} from "../search/settingsSearch";

interface SettingsSearchBarProps {
  isItalian: boolean;
  dynamicItems?: DynamicSearchItem[];
  onSelect: (hit: SettingsSearchHit) => void;
  placeholder?: string;
  limit?: number;
}

function renderHighlighted(text: string, query: string): ReactNode[] {
  const segments = highlightMatches(text, query);
  return segments.map((segment, index) =>
    segment.match ? (
      <mark key={index} className="qv-search-mark">
        {segment.text}
      </mark>
    ) : (
      segment.text
    ),
  );
}

function matchHint(hit: SettingsSearchHit, isItalian: boolean): string | null {
  if (hit.matchedVia === "concept") return isItalian ? "significato simile" : "related meaning";
  if (hit.matchedVia === "fuzzy") return isItalian ? "forse cercavi" : "did you mean";
  if (hit.dynamic && hit.matchedVia !== "title") return isItalian ? "dal portafoglio" : "from wallet";
  return null;
}

export function SettingsSearchBar({ isItalian, dynamicItems, onSelect, placeholder, limit = 8 }: SettingsSearchBarProps) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);

  const rootRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const listboxId = useId();

  const hits = useMemo(
    () => searchSettings(query, { isItalian, dynamicItems, limit }),
    [query, isItalian, dynamicItems, limit],
  );

  const showDropdown = open && query.trim().length > 0;
  const active = hits.length ? Math.min(activeIndex, hits.length - 1) : 0;

  // Cmd/Ctrl+K focuses the field, the convention shared with the settings shortcut.
  useEffect(() => {
    const onGlobalKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        inputRef.current?.focus();
        inputRef.current?.select();
        setOpen(true);
      }
    };
    window.addEventListener("keydown", onGlobalKey);
    return () => window.removeEventListener("keydown", onGlobalKey);
  }, []);

  // Click outside closes the dropdown without clearing the typed query.
  useEffect(() => {
    if (!showDropdown) return;
    const onPointerDown = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, [showDropdown]);

  const choose = (hit: SettingsSearchHit) => {
    onSelect(hit);
    setQuery("");
    setOpen(false);
    setActiveIndex(0);
    inputRef.current?.blur();
  };

  const clear = () => {
    setQuery("");
    setOpen(false);
    setActiveIndex(0);
    inputRef.current?.focus();
  };

  const onKeyDown = (event: { key: string; preventDefault: () => void }) => {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setOpen(true);
      setActiveIndex((index) => (hits.length ? (index + 1) % hits.length : 0));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setOpen(true);
      setActiveIndex((index) => (hits.length ? (index - 1 + hits.length) % hits.length : 0));
    } else if (event.key === "Enter") {
      const hit = hits[active] ?? hits[0];
      if (hit) {
        event.preventDefault();
        choose(hit);
      }
    } else if (event.key === "Escape") {
      event.preventDefault();
      setOpen(false);
      inputRef.current?.blur();
    }
  };

  const optionId = (index: number) => `${listboxId}-option-${index}`;

  return (
    <div className="qv-settings-search" ref={rootRef}>
      <div className={`qv-search-box${showDropdown ? " is-open" : ""}`}>
        <span className="qv-search-icon" aria-hidden="true">
          <svg width="14" height="14" viewBox="0 0 16 16" fill="none">
            <circle cx="7" cy="7" r="4.5" stroke="currentColor" strokeWidth="1.6" />
            <path d="M10.5 10.5 14 14" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
          </svg>
        </span>
        <input
          ref={inputRef}
          className="qv-search-input"
          type="text"
          role="combobox"
          aria-label={isItalian ? "Cerca nelle impostazioni" : "Search settings"}
          aria-expanded={showDropdown}
          aria-controls={listboxId}
          aria-autocomplete="list"
          aria-activedescendant={showDropdown && hits[active] ? optionId(active) : undefined}
          placeholder={placeholder ?? (isItalian ? "Cerca impostazioni…" : "Search settings…")}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setActiveIndex(0);
            setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onKeyDown={onKeyDown}
        />
        {query ? (
          <button
            type="button"
            className="qv-search-clear"
            aria-label={isItalian ? "Cancella ricerca" : "Clear search"}
            onClick={clear}
          >
            ×
          </button>
        ) : (
          <kbd className="qv-search-kbd">⌘K</kbd>
        )}
      </div>

      {showDropdown && (
        <div className="qv-search-dropdown" role="listbox" id={listboxId} aria-label={isItalian ? "Risultati" : "Results"}>
          {hits.length === 0 ? (
            <div className="qv-search-empty">
              {isItalian ? "Nessuna impostazione trovata. Prova un altro termine." : "No setting found. Try another word."}
            </div>
          ) : (
            hits.map((hit, index) => {
              const hint = matchHint(hit, isItalian);
              return (
                <button
                  key={`${hit.anchorId}-${hit.dynamic?.id ?? index}`}
                  type="button"
                  id={optionId(index)}
                  role="option"
                  aria-selected={index === active}
                  className={`qv-search-hit${index === active ? " is-active" : ""}`}
                  onMouseEnter={() => setActiveIndex(index)}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => choose(hit)}
                >
                  <span className="qv-search-hit-top">
                    <span className="qv-search-hit-title">{renderHighlighted(hit.title, query)}</span>
                    <span className="qv-search-hit-tab">{SettingsTabLabel(hit.tab, isItalian)}</span>
                  </span>
                  {hit.description && <span className="qv-search-hit-desc">{hit.description}</span>}
                  {hint && <span className="qv-search-hit-why">{hint}</span>}
                </button>
              );
            })
          )}
        </div>
      )}
    </div>
  );
}
