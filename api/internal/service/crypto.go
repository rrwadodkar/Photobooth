package service

import "photobooth-api/internal/repository"

// EncryptSettingSecret delegates AES-256-GCM setting encryption to repository.
var EncryptSettingSecret = repository.EncryptSettingSecret

// DecryptSettingSecret delegates AES-256-GCM setting decryption to repository.
var DecryptSettingSecret = repository.DecryptSettingSecret
