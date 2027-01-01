{
  "id": "{{.ID}}",
  "name": "{{.Name}}",
  "version": "{{.Version}}",
  "description": "{{.Description}}",
  "transport": "http",
  "entrypoint": "./{{.Entrypoint}}",
  "sdkVersion": "{{.SDKVersion}}",
  "permissions": ["entries:read"],
  "contributions": [
    {
      "id": "hi",
      "surface": "entry.contextmenu",
      "action": "hi",
      "label": "{{.Name}}",
      "selection": "single"
    }
  ]
}
