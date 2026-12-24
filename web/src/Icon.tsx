const paths = {
  logo: "M4 5h16v5H4zM4 14h16v5H4zM8 7.5h.01M8 16.5h.01",
  overview: "M4 4h7v7H4zM13 4h7v4h-7zM13 11h7v9h-7zM4 14h7v6H4z",
  vms: "M3 5h18v11H3zM8 20h8M12 16v4",
  network: "M8 20V5M8 5 4.5 8.5M8 5l3.5 3.5M16 4v15M16 19l-3.5-3.5M16 19l3.5-3.5",
  down: "M12 4v15M12 19l-6-6M12 19l6-6",
  up: "M12 20V5M12 5l-6 6M12 5l6 6",
  play: "M8 5l11 7-11 7z",
  power: "M12 3v9M7 6.5a8 8 0 1 0 10 0",
  pause: "M9 5v14M15 5v14",
  lock: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3",
  chevron: "M9 6l6 6-6 6",
  copy: "M9 9h10v11H9zM5 15V4h10",
  journal: "M6 4h12v16H6zM9 8h6M9 12h6M9 16h4",
  disc: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4z",
  cleanup: "M4 7h16M9.5 7V4h5v3M6 7l1 13h10l1-13M10 11v5.5M14 11v5.5",
  tasks: "M4 6l1.5 1.5L8.5 4.5M12 6.5h8M4 13l1.5 1.5L8.5 11.5M12 13.5h8M12 20h8M5 20h2",
  update: "M12 4v11M7 10l5 5 5-5M5 20h14",
  bell: "M6 17h12l-1.5-2V10a4.5 4.5 0 0 0-9 0v5zM10 20a2 2 0 0 0 4 0",
  devices: "M7 7h10v10H7zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4",
  user: "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4.5 20a7.5 7.5 0 0 1 15 0",
  sidebar: "M4 5h16v14H4zM9 5v14",
  settings: "M4 7h10M18 7h2M4 17h4M12 17h8M14 5v4M8 15v4",
  terminal: "M4 5h16v14H4zM7.5 9.5 10 12l-2.5 2.5M12 15h4.5",
  key: "M8.5 15.5a4 4 0 1 1 3-6.7L20 8.8v3h-2.5v2.5H15v-2.5h-2.6a4 4 0 0 1-3.9 3.7z",
  book: "M5 4h9a3 3 0 0 1 3 3v13H8a3 3 0 0 1-3-3zM5 17a3 3 0 0 1 3-3h9",
  users: "M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20a6.5 6.5 0 0 1 13 0M16 4.5a3.5 3.5 0 0 1 0 6.5M18 14a6.5 6.5 0 0 1 3.5 6",
  certificate: "M4 4h16v11H4zM8 8h8M8 11h5M14.5 15v5l2-1.5 2 1.5v-5",
  firewall: "M4 5h16v14H4zM4 9.7h16M4 14.3h16M9.5 5v4.7M14.5 9.7v4.6M9.5 14.3V19",
  forward: "M4 8h13M13 4l4 4-4 4M20 16H7M11 12l-4 4 4 4",
  alert: "M12 4 2.8 20h18.4zM12 10v4.5M12 17.2h.01",
  check: "M4.5 12.5l5 5 10-11",
  close: "M6 6l12 12M18 6 6 18",
  more: "M5 12h.01M12 12h.01M19 12h.01",
  grip: "M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01",
  folder: "M3 6h6l2 2.5h10V19H3z",
  nodes: "M5 5h5v5H5zM14 5h5v5h-5zM9.5 14h5v5h-5zM10 7.5h4M7.5 10l3.5 4M16.5 10 13 14",
  clock: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7v5l3 2",
  light: "M9 18h6M10 21h4M12 3a6 6 0 0 0-3.5 10.9c.6.5 1 1.2 1 2.1h5c0-.9.4-1.6 1-2.1A6 6 0 0 0 12 3z",
  health: "M3 12h4l2.5-6 4 12 2.5-6h5",
  processes: "M4 19V9M10 19V5M16 19v-7M21 19H3",
  globe: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c5 5.5 5 12.5 0 18M12 3c-5 5.5-5 12.5 0 18",
  names: "M4 5h9l3 3.5-3 3.5H4zM8 8.5h.01M11 15h9M11 19h6",
  shield: "M12 3l7 3v5c0 4.5-3 8.2-7 10-4-1.8-7-5.5-7-10V6zM9 12l2 2 4-4",
} as const;

/** GitHub's mark (Octicons mark-github, MIT). Filled, unlike the outline icons above. */
export function GitHubMark() {
  return (
    <svg className="icon github-mark" viewBox="0 0 16 16" aria-hidden="true">
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8z" />
    </svg>
  );
}

export function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg className="icon" viewBox="0 0 24 24" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}
