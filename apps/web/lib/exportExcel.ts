export async function exportExcel(filename: string, headers: string[], rows: string[][]) {
  if (rows.length >= 1048576) throw new Error('Jumlah baris melebihi kapasitas satu lembar Excel.')
  const { default: writeExcelFile } = await import('write-excel-file/browser')
  const heading = headers.map(value => ({ value, fontWeight: 'bold' as const }))
  // Strings preserve SKUs, long identifiers and user-entered text as literal cells.
  await writeExcelFile([heading, ...rows]).toFile(filename.replace(/\.xlsx$/i, '') + '.xlsx')
}
