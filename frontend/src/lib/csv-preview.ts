export function readCsvPreview(source: string): string[][] {
  const text = source.replace(/\r\n/g, "\n");
  const field = /(?:"((?:[^"]|"")*)"|([^",\n]*))(,|\n|$)/y;
  const rows: string[][] = [];
  let offset = 0;

  while (offset < text.length && rows.length < 6) {
    if (text[offset] === "\n") {
      offset++;
      continue;
    }

    const row: string[] = [];
    let delimiter: string;
    do {
      field.lastIndex = offset;
      const match = field.exec(text);
      if (!match) {
        throw new Error(`Check the quotation marks in CSV record ${rows.length + 1}.`);
      }
      row.push((match[1]?.replace(/""/g, '"') ?? match[2]).trim());
      offset = field.lastIndex;
      delimiter = match[3];
    } while (delimiter === ",");
    rows.push(row);
  }

  return rows;
}
