package fee

const (
	EventInvoiceIssued         = "finance.InvoiceIssued.v1"
	EventInvoiceBalanceChanged = "finance.InvoiceBalanceChanged.v1"
	EventInstalmentOverdue     = "finance.InstalmentOverdue.v1"
)

var EventTypes = []string{EventInvoiceIssued, EventInvoiceBalanceChanged, EventInstalmentOverdue}
