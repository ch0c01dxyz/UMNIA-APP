// Prepare only the pixels for preview. The API validates and re-encodes the PNG.
export async function documentImage(file: File, width: number, height: number): Promise<string> {
  const url = URL.createObjectURL(file)
  try {
    const img = new Image()
    img.src = url
    await img.decode()
    let scale = Math.min(1, width / img.width, height / img.height)
    const canvas = document.createElement('canvas')
    for (let attempt = 0; attempt < 5; attempt++) {
      canvas.width = Math.max(1, Math.round(img.width * scale))
      canvas.height = Math.max(1, Math.round(img.height * scale))
      canvas.getContext('2d')!.drawImage(img, 0, 0, canvas.width, canvas.height)
      const png = canvas.toDataURL('image/png').split(',')[1]
      if (png && atob(png).length <= 128 * 1024) return png
      scale *= 0.8
    }
    throw new Error('Image too large')
  } finally {
    URL.revokeObjectURL(url)
  }
}
