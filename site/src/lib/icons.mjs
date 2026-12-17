// The site's small drawings: 24px grid, ink strokes (the stroke width is set in CSS). The docs overview
// shows one per page; the home page shows one per "Why browserfriend" point. A name without a drawing
// gets the plain dot.

const DOCS = {
  Install:
    '<path d="M12 4v11"/><path d="M7.5 10.5 12 15l4.5-4.5"/><path d="M4.5 16.5v2a1.5 1.5 0 0 0 1.5 1.5h12a1.5 1.5 0 0 0 1.5-1.5v-2"/>',
  Usage:
    '<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M7 10l3 2.5L7 15"/><path d="M12.5 15H17"/>',
  Settings:
    '<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>',
  "How it works":
    '<rect x="3" y="9.5" width="6" height="5" rx="1.2"/><rect x="15" y="4" width="6" height="5" rx="1.2"/><rect x="15" y="15" width="6" height="5" rx="1.2"/><path d="M9 12h3m0 0V6.5h3M12 12v5.5h3"/>',
  "Bot detection":
    '<path d="M12 3.2 19 6v5.5c0 4.3-3 7.7-7 9.3-4-1.6-7-5-7-9.3V6z"/><path d="M9 12l2.2 2.2L15.2 10"/>',
  Comparison: '<path d="M4 20h16"/><path d="M6.5 20v-5M11 20V8M15.5 20v-8.5"/>',
  Security:
    '<rect x="5" y="10.5" width="14" height="9.5" rx="2"/><path d="M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5"/><path d="M12 14.5v2"/>',
  Embedding: '<path d="M8.5 7 3.5 12l5 5M15.5 7l5 5-5 5"/><path d="M13.5 5l-3 14"/>',
  FAQ: '<circle cx="12" cy="12" r="8.5"/><path d="M9.6 9.6a2.5 2.5 0 1 1 3.3 2.4c-.6.2-.9.7-.9 1.3v.4"/><path d="M12 16.6h.01"/>',
};

const REASONS = {
  "Acts like a person": '<path d="M6 3.5l4.6 14.2 2.1-5.9 5.8-2.1z"/><path d="M13.5 13.5l5 5"/>',
  "Hard to tell from a person":
    '<path d="M5 11a7 7 0 0 1 12.2-4.7"/><path d="M19 11v1.5"/><path d="M8.6 20.2c.9-2.1 1.4-4.5 1.4-7.2a2 2 0 0 1 4 0c0 3-.4 5.6-1.3 7.8"/><path d="M16.6 18.6c.3-1.7.4-3.6.4-5.6"/><path d="M5.2 16.8c.5-1.1.8-2.4.8-3.8"/>',
  "Fewer tokens": '<path d="M4 6h16M4 10.5h11M4 15h6.5M4 19.5h3"/>',
  "Its own browser":
    '<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M3 9h18"/><path d="M6 6.8h.01M8.5 6.8h.01"/>',
  "Blocks prompt injection":
    '<circle cx="6" cy="6.5" r="2.6"/><circle cx="6" cy="17.5" r="2.6"/><path d="M8.2 8 19.5 19M8.2 16 19.5 5"/>',
  "You stay in charge":
    '<path d="M12 3.5 5 6.4v5.1c0 4.1 2.9 7.5 7 9 4.1-1.5 7-4.9 7-9V6.4z"/><path d="M9 12.2l2.1 2.1 4-4.2"/>',
  "Sandboxed programs":
    '<path d="M12 3.2l7.8 4.4v8.8L12 20.8l-7.8-4.4V7.6z"/><path d="M4.4 7.7 12 12l7.6-4.3M12 12v8.6"/>',
  "Build on it": DOCS.Embedding,
  "Extras when you need them":
    '<rect x="2.5" y="7" width="19" height="10" rx="5"/><circle cx="16.5" cy="12" r="2.6"/>',
};

const DOT = '<circle cx="12" cy="12" r="3"/>';

export const docsIcon = (page) => DOCS[page] ?? DOT;
export const reasonIcon = (title) => REASONS[title] ?? DOT;
