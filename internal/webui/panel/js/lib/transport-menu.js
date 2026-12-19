// Join presentation metadata to the choices already supported by this form.
// A catalogue entry cannot add a choice, and a new choice is still visible
// if the catalogue has not yet been updated to classify it.
export function groupTransportOptions(menu = [], options = []) {
  const remaining = new Map(options.map(option => [option.value, option]));
  const groups = menu.map(family => {
    const entries = [];
    for (const id of family.members) {
      if (!remaining.has(id)) continue;
      entries.push(remaining.get(id));
      remaining.delete(id);
    }
    return { id: family.id, label: family.label, entries };
  });
  if (remaining.size) {
    let other = groups.find(family => family.id === 'other');
    if (!other) {
      other = { id: 'other', label: 'Other protocols', entries: [] };
      groups.push(other);
    }
    other.entries.push(...remaining.values());
  }
  return groups.filter(family => family.entries.length);
}

export function chooseTransportGroup(groups, current, requested) {
  return groups.find(family => family.id === requested)
    || groups.find(family => family.entries.some(entry => entry.value === current))
    || groups[0];
}
