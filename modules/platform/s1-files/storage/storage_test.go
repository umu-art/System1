package storage

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestKey(t *testing.T) {
	serviceID, dialogID, fileID := uuid.New(), uuid.New(), uuid.New()

	require.Equal(t, serviceID.String()+"/service/"+fileID.String(), Key(serviceID, nil, fileID))
	require.Equal(t, serviceID.String()+"/dialogs/"+dialogID.String()+"/"+fileID.String(), Key(serviceID, &dialogID, fileID))
}
