package cloud

import (
	"context"
	"net/url"
)

func (c Client) RequestRecovery(ctx context.Context,email string)(bool,error) {
	var out struct { DeliveryAvailable bool `json:"deliveryAvailable"` }
	err:=c.request(ctx,"POST","/api/v1/auth/recovery/request",map[string]string{"email":email},&out)
	return out.DeliveryAvailable,err
}
func (c Client) ConfirmRecovery(ctx context.Context,token,password string)error {
	return c.request(ctx,"POST","/api/v1/auth/recovery/confirm",map[string]string{"token":token,"password":password},nil)
}
func (c Client) RequestVerification(ctx context.Context)error {
	return c.request(ctx,"POST","/api/v1/account/email/request",nil,nil)
}
func (c Client) ConfirmVerification(ctx context.Context,token string)error {
	return c.request(ctx,"POST","/api/v1/account/email/confirm",map[string]string{"token":token},nil)
}
func (c Client) ChangePassword(ctx context.Context,current,next string)error {
	return c.request(ctx,"POST","/api/v1/account/password",map[string]string{"currentPassword":current,"newPassword":next},nil)
}
func (c Client) RenameDevice(ctx context.Context,id,name string)error {
	return c.request(ctx,"PATCH","/api/v1/devices/"+url.PathEscape(id),map[string]string{"name":name},nil)
}
