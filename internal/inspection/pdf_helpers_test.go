package inspection

import "github.com/herald-email/herald-mail-app/internal/models"

func modelsAttachmentPDF(data []byte) models.Attachment {
	return models.Attachment{MIMEType: "application/pdf", Filename: "fixture.pdf", Data: data, Size: len(data)}
}
