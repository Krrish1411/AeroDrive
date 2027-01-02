package tg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func (b *GotdAuthBackend) exportQRTokenOnce(ctx context.Context, apiID int, apiHash string) ([]byte, int64, error) {
	client := b.newClient(apiID, apiHash)
	var token []byte
	var expiresAt int64
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		res, eErr := client.API().AuthExportLoginToken(runCtx, &tg.AuthExportLoginTokenRequest{
			APIID:   apiID,
			APIHash: apiHash,
		})
		if eErr != nil {
			if is2FANeeded(eErr) {
				return ErrPasswordNeeded
			}
			return eErr
		}
		switch lt := res.(type) {
		case *tg.AuthLoginToken:
			token = lt.Token
			expiresAt = int64(lt.Expires)
			return nil
		case *tg.AuthLoginTokenSuccess:
			return ErrQRAuthorized
		case *tg.AuthLoginTokenMigrateTo:
			if mErr := client.MigrateTo(runCtx, lt.DCID); mErr != nil {
				return mErr
			}
			imp, iErr := client.API().AuthImportLoginToken(runCtx, lt.Token)
			if iErr != nil {
				if is2FANeeded(iErr) {
					return ErrPasswordNeeded
				}
				return iErr
			}
			if _, ok := imp.(*tg.AuthLoginTokenSuccess); ok {
				return ErrQRAuthorized
			}
			return fmt.Errorf("tg.gotd.exportQR: unexpected migrate response %T", imp)
		default:
			return fmt.Errorf("tg.gotd.exportQR: unexpected response %T", res)
		}
	})
	return token, expiresAt, runErr
}

func is2FANeeded(err error) bool {
	return errors.Is(err, ErrPasswordNeeded) ||
		errors.Is(err, auth.ErrPasswordAuthNeeded) ||
		tgerr.Is(err, "SESSION_PASSWORD_NEEDED")
}

// RemoteLogout invokes MTProto auth.logOut best-effort with a 5-second timeout (#21).
func (b *GotdAuthBackend) RemoteLogout(ctx context.Context) error {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if b.userClient != nil {
		if !b.userClient.revoking.CompareAndSwap(false, true) {
			return nil
		}
		defer b.userClient.revoking.Store(false)
		return b.userClient.Run(callCtx, func(runCtx context.Context, client *telegram.Client) error {
			_, err := client.API().AuthLogOut(runCtx)
			return err
		})
	}
	apiID, apiHash, err := b.creds()
	if err != nil {
		return err
	}
	client := b.newClient(apiID, apiHash)
	return client.Run(callCtx, func(runCtx context.Context) error {
		_, err := client.API().AuthLogOut(runCtx)
		return err
	})
}
