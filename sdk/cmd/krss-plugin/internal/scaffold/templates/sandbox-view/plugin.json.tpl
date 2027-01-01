{
  "id": "{{.ID}}",
  "name": "{{.Name}}",
  "version": "{{.Version}}",
  "description": "{{.Description}}",
  "transport": "http",
  "entrypoint": "./{{.Entrypoint}}",
  "sdkVersion": "{{.SDKVersion}}",
  "permissions": ["ui:custom"],
  "views": [
    {
      "id": "panel",
      "label": "{{.Name}}",
      "kind": "custom",
      "entry": "index.html"
    }
  ]
}
