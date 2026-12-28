import { createContext, useContext } from 'react'

export type PictureKind = 'person' | 'agent' | 'team'

export const picturesKey = ['pictures'] as const

/** Where the picture of someone is, by "kind id". */
export type Pictures = ReadonlyMap<string, string>

export const pictureKey = (kind: PictureKind, id: string) => `${kind} ${id}`

export const PicturesContext = createContext<Pictures>(new Map())

/** The address of a picture, or undefined when there is none the caller may see. */
export function usePicture(kind: PictureKind, id: string | undefined): string | undefined {
  const pictures = useContext(PicturesContext)
  return id ? pictures.get(pictureKey(kind, id)) : undefined
}

// Twice the largest size shown. As a PNG it always fits in what the server takes.
const SIDE = 384

/** The middle square of an image file, small enough to send: a phone's photo weighs several megabytes. */
export async function shrink(file: File): Promise<Blob> {
  let image: ImageBitmap
  try {
    image = await createImageBitmap(file)
  } catch {
    throw new Error('That file is not an image this browser can read. Use a PNG, JPEG or WebP.')
  }
  const side = Math.min(image.width, image.height)
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = SIDE
  const brush = canvas.getContext('2d')
  if (!brush) throw new Error('This browser cannot prepare the image.')
  brush.imageSmoothingQuality = 'high'
  brush.drawImage(image, (image.width - side) / 2, (image.height - side) / 2, side, side, 0, 0, SIDE, SIDE)
  image.close()
  return new Promise((resolve, reject) =>
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('This browser cannot prepare the image.'))), 'image/png'),
  )
}
