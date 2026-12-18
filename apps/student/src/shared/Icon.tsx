const paths = {
  expand:"M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6",
  collapse:"M9 3v6H3m18 0h-6V3m0 18v-6h6M3 15h6v6",
  rotate:"M20 10a8 8 0 1 0-1 7M20 4v6h-6",
  jump:"M20 5v9H4m6-6-6 6 6 6",
  calendar: "M4 5h16v16H4z M8 3v4m8-4v4M4 10h16M8 15h3",
  announce: "M3 9h5l12-5v15L8 14H3z M7 14l2 6h3l-2-5",
  folder: "M3 5h7l2 3h9v12H3z M3 11h18",
  addImage: "M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7 M4 20l9-9a2 2 0 0 1 3 0l5 5 M10 8a2 2 0 1 1-4 0 2 2 0 1 1 4 0 M16 5h6m-3-3v6",
  records: "M6 3h12a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2ZM8 8h8M8 12h8M8 16h4",
  next: "m9 5 7 7-7 7",
  exit: "M10 4H4v16h6 M10 12h11m-5-5 5 5-5 5",
  shield: "M12 2 3 6v5q0 7 9 11 9-4 9-11V6z M8 12l3 3 5-6",
  devices: "M11 16H2V4h16v3 M6 20h5 M14 10h8v11h-8z",
  key: "M13 14a6 6 0 1 0-3-3l-8 8v3h4v-3h3v-2z M16 7h.1",
  home: "M3 10 12 3l9 7v10H3z M9 20v-6h6v6",
  person:
    "M20 21v-1a6 6 0 0 0-6-6h-4a6 6 0 0 0-6 6v1 M16 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0",
  lock: "M7 10V7a5 5 0 0 1 10 0v3 M6 10h12a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2 M12 14v3",
  eye: "M2 12Q12 -3 22 12Q12 27 2 12Z M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0",
  hidden:
    "M3 3l18 18 M9 5Q16 3 22 12l-3 4 M5 8l-3 4q6 9 14 6 M10 10a3 3 0 0 0 4 4",
  arrow: "M4 12h16m-7-7 7 7-7 7",
  help: "M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0 M9 9a3 3 0 1 1 4 2.8q-1 .4-1 2.2 M12 17v.1",
  check: "m5 12 5 5 9-10",
};
export function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg
      aria-hidden="true"
      width="22"
      height="22"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[name]} />
    </svg>
  );
}
