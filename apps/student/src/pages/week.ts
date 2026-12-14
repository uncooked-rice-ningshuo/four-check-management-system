/** Local calendar only. Never infer an academic week from the device clock. */
export function currentWeek(today: Date) {
  const offset = (today.getDay() + 6) % 7;
  return Array.from("一二三四五六日", (label, index) => {
    const date = new Date(today);
    date.setDate(today.getDate() + index - offset);
    return { label, day: date.getDate(), current: index === offset };
  });
}
