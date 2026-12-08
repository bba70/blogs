export interface ImportAsset { path: string; sha256: string; media_type: string; size: number }
export interface ImportPreview {
  import_id: string
  preview_version: string
  file_type: 'md' | 'zip'
  manifest: { title: string; summary: string; tags: string[]; cover_path: string; source_url: string }
  markdown: string
  assets: ImportAsset[]
  warnings: string[]
  blocking_errors: string[]
  source_trust: 'none' | 'declared' | 'verified'
  status: string
  expires_at: string
  post_id: number | null
}
export interface ImportOptions {
  preview_version: string
  idempotency_key: string
  title: string
  slug: string
  summary: string
  tags: string[]
  accept_external_images: boolean
}
export interface ImportResult { post_id: number; slug: string; edit_path: string; duplicate: boolean }
