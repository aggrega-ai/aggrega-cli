package thing

import cerrors "example.test/adviceplant/pkg/errors"

func ErrPlantedRemedy() error { return errPlantedRemedy }

var errPlantedRemedy = cerrors.Register("thing/planted-remedy", cerrors.Meta{
	ShortCode: "E9901",
	Message:   "the key is declared twice, remove the key",
})

func ErrPlantedStatement() error { return errPlantedStatement }

var errPlantedStatement = cerrors.Register("thing/planted-statement", cerrors.Meta{
	ShortCode: "E9902",
	Message:   "the key was set twice",
})
