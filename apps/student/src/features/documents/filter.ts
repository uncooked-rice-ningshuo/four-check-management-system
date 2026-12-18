import type { DocumentItem, DocumentKind } from "./api";

export type DocumentFilters = {
  term: string;
  week: string;
  status: string;
  year: string;
  type: string;
  search: string;
  from: string;
  to: string;
};

export const emptyFilters: DocumentFilters = {
  term: "", week: "", status: "", year: "", type: "", search: "", from: "", to: "",
};

export function filterDocuments(items: DocumentItem[], kind: DocumentKind, filters: DocumentFilters) {
  const search = filters.search.trim().toLocaleLowerCase();
  return items.filter((item) =>
    (!filters.term || item.semesterName === filters.term) &&
    (!filters.from || item.date >= filters.from) &&
    (!filters.to || item.date <= filters.to) &&
    (kind === "reports"
      ? (!filters.week || String(item.weekNo) === filters.week) &&
        (!filters.status || (filters.status === "finalized") === item.finalized)
      : (!filters.year || item.date.startsWith(filters.year + "-")) &&
        (!filters.type || item.typeName === filters.type) &&
        (!search || `${item.title} ${item.number}`.toLocaleLowerCase().includes(search)))
  );
}
