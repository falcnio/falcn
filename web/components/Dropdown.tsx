"use client";

import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";

export type DropdownOption = { value: string; label: string };

// Falcn's own single-choice list (WAI-ARIA combobox pattern). The hidden input
// keeps the choice in the surrounding form. Long lists get a search box.
export default function Dropdown({ id, name, value, options, onChange, searchHotkey }: {
  id: string;
  name: string;
  value: string;
  options: DropdownOption[];
  onChange: (value: string) => void;
  searchHotkey?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [term, setTerm] = useState("");
  const [active, setActive] = useState(0);
  const [place, setPlace] = useState<CSSProperties>({});
  const trigger = useRef<HTMLButtonElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const typed = useRef({ text: "", at: 0 });
  const listId = useId();
  const searchable = options.length > 10;
  const shown = term ? options.filter(o => o.label.toLowerCase().includes(term.toLowerCase())) : options;
  const current = options.find(o => o.value === value);
  const activeId = open && shown[active] ? listId + "-" + active : undefined;

  function show() {
    setTerm("");
    setActive(Math.max(0, options.findIndex(o => o.value === value)));
    setOpen(true);
  }
  function close(refocus = true) {
    setOpen(false);
    if (refocus) trigger.current?.focus();
  }
  function choose(option: DropdownOption) {
    close();
    if (option.value !== value) onChange(option.value);
  }

  // Fixed positioning escapes scrolling panels. Open upwards near the bottom.
  useLayoutEffect(() => {
    if (!open) return;
    function position() {
      const box = trigger.current!.getBoundingClientRect();
      const below = window.innerHeight - box.bottom - 12;
      const above = box.top - 12;
      const up = below < 260 && above > below;
      setPlace({
        left: box.left, width: box.width, maxHeight: Math.min(380, up ? above : below),
        ...(up ? { bottom: window.innerHeight - box.top + 6 } : { top: box.bottom + 6 }),
      });
    }
    position();
    window.addEventListener("resize", position);
    window.addEventListener("scroll", position, true);
    return () => {
      window.removeEventListener("resize", position);
      window.removeEventListener("scroll", position, true);
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const outside = (e: PointerEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [open]);

  useEffect(() => {
    if (activeId) document.getElementById(activeId)?.scrollIntoView({ block: "nearest" });
  }, [activeId]);

  function onKeyDown(event: KeyboardEvent) {
    const { key } = event;
    if (!open) {
      if (key === "ArrowDown" || key === "ArrowUp" || key === "Enter" || key === " ") { event.preventDefault(); show(); }
      return;
    }
    const move = (index: number) => { event.preventDefault(); setActive(Math.max(0, Math.min(shown.length - 1, index))); };
    if (key === "ArrowDown") move(active + 1);
    else if (key === "ArrowUp") move(active - 1);
    else if (key === "Home") move(0);
    else if (key === "End") move(shown.length - 1);
    else if (key === "Enter" || (key === " " && !searchable)) {
      event.preventDefault();
      if (shown[active]) choose(shown[active]);
    } else if (key === "Escape") { event.preventDefault(); close(); }
    else if (key === "Tab") setOpen(false);
    else if (!searchable && key.length === 1) {
      const now = Date.now();
      typed.current = { text: (now - typed.current.at < 600 ? typed.current.text : "") + key.toLowerCase(), at: now };
      const found = shown.findIndex(o => o.label.toLowerCase().startsWith(typed.current.text));
      if (found >= 0) setActive(found);
    }
  }

  return (
    <div className="dropdown" ref={root} onBlur={e => {
      if (e.relatedTarget && !root.current?.contains(e.relatedTarget as Node)) setOpen(false);
    }}>
      <input type="hidden" name={name} value={value} />
      <button ref={trigger} id={id} type="button" className="dropdown-trigger" role="combobox"
        aria-expanded={open} aria-controls={listId} aria-haspopup="listbox" aria-activedescendant={activeId}
        data-search-input={searchHotkey ? true : undefined}
        onClick={() => (open ? close() : show())} onKeyDown={onKeyDown}>
        <span>{current?.label ?? value}</span>
      </button>
      {open && (
        <div className="dropdown-panel" style={place}>
          {searchable && (
            <input autoFocus type="search" className="dropdown-search" value={term} placeholder="Type to find"
              aria-label="Find an option" aria-controls={listId} aria-activedescendant={activeId}
              onChange={e => { setTerm(e.target.value); setActive(0); }} onKeyDown={onKeyDown} />
          )}
          <ul ref={list} id={listId} role="listbox" aria-labelledby={id}>
            {shown.map((option, index) => (
              <li key={option.value} id={listId + "-" + index} role="option" aria-selected={option.value === value}
                data-active={index === active}
                onPointerMove={() => setActive(index)}
                onPointerDown={e => e.preventDefault()}
                onClick={() => choose(option)}>
                {option.label}
              </li>
            ))}
          </ul>
          {!shown.length && <p className="hint">No matches</p>}
        </div>
      )}
    </div>
  );
}
